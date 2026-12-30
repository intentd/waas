package services

// Project is how a service's code is built: its type (dotnet, nx, …; "" is
// none), the version of the type's toolchain (.NET's, Node's for nx), and
// the image the toolchain runs in ("" is the type's own for the version).
//
// "project" is an object of type, version, image and name, or the type alone:
// "project": "dotnet" is {"type": "dotnet"}. A service's project merges
// over its repository's key by key, so it can change only the version.
type Project struct {
	Type    string `json:"type,omitempty"`
	Version string `json:"version,omitempty"`
	Image   string `json:"image,omitempty"`
	// Name is the project's name in its workspace: an Nx project's; ""
	// is the service's name.
	Name string `json:"name,omitempty"`
	// Run, set, builds instead of the type's commands: a shell script, one
	// line or a block, run as a test's run is.
	Run string `json:"run,omitempty"`
}

var projectKeys = []string{"type", "version", "image", "name", "run"}

// parseProject checks the project at key of o, and writes a shorthand back
// as the object it stands for.
func parseProject(o object, key string) {
	text, obj := o.TextOrObject(key, "a project type, or an object of type, version and image")
	if obj == nil {
		if text != "" {
			o.m[key] = map[string]any{"type": text}
		}
		return
	}
	for _, k := range projectKeys {
		obj.Text(k)
	}
}

// Project is e's project.
func (e Entry) Project() Project {
	o, ok := e.fields().Object("project", "an object")
	if !ok {
		return Project{}
	}
	return Project{Type: o.Text("type"), Version: o.Text("version"), Image: o.Text("image"), Name: o.Text("name"), Run: o.Text("run")}
}
