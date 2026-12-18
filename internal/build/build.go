// Package build builds a service: its project, then its image. Each step
// is commands (internal/command) that are returned before they run, so the
// tests check what would run without running it.
//
// A project is commands run before the image build, in a toolchain image:
// the project's run, else its type's default. A type is a default image and
// default commands, nothing more:
//
//   - dotnet: dotnet restore, in .NET's SDK
//   - nx: npm ci, then npx nx build <name>, in Node
//   - any other type (none, generic, node, …): nothing; the Dockerfile does
//     it all
//
// Only Docker is needed on the runner.
package build

import (
	"context"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"

	"github.com/intentd/waas/internal/command"
)

// Types are the project types with default commands; ".net" is dotnet too.
var Types = []string{DotnetType, NxType}

// Type names.
const (
	DotnetType = "dotnet"
	NxType     = "nx"
	NoneType   = "none"
)

// Settings are what a project build is told.
type Settings struct {
	// Root is the repository's root; "" is the working directory.
	Root string
	// Version is the toolchain's version (.NET's, Node's for nx); "" is
	// the type's default.
	Version string
	// Image is the toolchain's image; "" is the type's for Version, and
	// none for a type without one: the runner.
	Image string
	// Name is the project's name in its workspace: an Nx project's.
	Name string
	// Run, set, builds instead of the type's commands: a shell script, run
	// as a test's run is, with sh -e -c.
	Run string
	// Service is what the service delivers as, for $WAAS_SERVICE.
	Service string
}

// Project is a service's code build: commands run before its image is
// built.
type Project struct {
	typ string
	s   Settings
}

// New is the project of type typ ("" is none), told s.
func New(typ string, s Settings) (Project, error) {
	if s.Root == "" {
		s.Root = "."
	}
	typ = typeName(typ)
	if typ == "" {
		typ = NoneType
	}
	if typ == NxType && s.Run == "" && s.Name == "" {
		return Project{}, errors.New("nx: the Nx project's name is not set")
	}
	return Project{typ: typ, s: s}, nil
}

// Type is the project's type; "" is none.
func (p Project) Type() string {
	if p.typ == "" {
		return NoneType
	}
	return p.typ
}

// Commands are what the build runs, in order: the project's run, else its
// type's default; none for a type without one.
func (p Project) Commands() []command.Command {
	var cmds []command.Command
	switch {
	case p.s.Run != "":
		cmds = []command.Command{command.Args("sh", "-e", "-c", p.s.Run)}
	case p.typ == DotnetType:
		cmds = []command.Command{command.Args("dotnet", "restore")}
	case p.typ == NxType:
		cmds = []command.Command{command.Args("npm", "ci"), command.Args("npx", "nx", "build", p.s.Name)}
	}
	for i := range cmds {
		cmds[i].Dir = p.s.Root
		if p.s.Service != "" {
			cmds[i].Env = map[string]string{"WAAS_SERVICE": p.s.Service}
		}
	}
	return cmds
}

// Toolchain is where the commands run: the project's image, else its
// type's for its version, else the runner.
func (p Project) Toolchain() Toolchain {
	image := p.s.Image
	if image == "" {
		image = ImageFor(p.typ, p.s.Version)
	}
	return Toolchain{Image: image, Root: p.s.Root}
}

// Run builds p: its commands, each announced on out with its output
// streamed there. A failed command's error is a *Failed.
func Run(ctx context.Context, p Project, out io.Writer) error {
	where := ""
	if image := p.Toolchain().Image; image != "" {
		where = " (in " + image + ")"
	}
	for _, c := range p.Commands() {
		fmt.Fprintf(out, "▶ build%s: %s\n", where, c)
		c, err := p.Toolchain().Wrap(c)
		if err != nil {
			return err
		}
		if err := runLogged(ctx, c, out); err != nil {
			return err
		}
	}
	return nil
}

// Failed is a build command that failed, with its whole output.
type Failed struct {
	Command string
	Code    int
	Output  string
}

func (e *Failed) Error() string {
	return fmt.Sprintf("%s: exit code %d", e.Command, e.Code)
}

// runLogged runs c, streaming its output to out; a non-zero exit is a
// *Failed holding the output, for Excerpt.
func runLogged(ctx context.Context, c command.Command, out io.Writer) error {
	c.Stream = out
	r, err := command.Run(ctx, c)
	if err != nil {
		return err
	}
	if r.ExitCode != 0 {
		return &Failed{Command: r.Command, Code: r.ExitCode, Output: r.Output}
	}
	return nil
}

var (
	ansiRE  = regexp.MustCompile(`\x1b\[[0-9;]*[A-Za-z]`)
	errorRE = regexp.MustCompile(`(?i)error|failed|not found|undefined|cannot find module|heap out of memory|ERR!`)
)

// excerptLines is how much of a log Excerpt keeps.
const excerptLines = 50

// Excerpt is the part of a failed build's log worth reading: its last
// lines that look like errors, else its last lines; colours stripped.
func Excerpt(log string) string {
	lines := strings.Split(strings.TrimRight(ansiRE.ReplaceAllString(log, ""), "\n"), "\n")
	var errs []string
	for _, l := range lines {
		if errorRE.MatchString(l) {
			errs = append(errs, l)
		}
	}
	if len(errs) == 0 {
		errs = lines
	}
	if len(errs) > excerptLines {
		errs = errs[len(errs)-excerptLines:]
	}
	return strings.Join(errs, "\n")
}
