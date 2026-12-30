package services

import "fmt"

// checkDuplicates refuses a service listed twice for a repository: its tag
// would be written by whichever came last. With includes, two files can say
// the same service without either seeing the other.
func checkDuplicates(f *File, root object) {
	seen := map[string]int{}
	for i, e := range f.Services {
		key := e.Repository() + "\x00" + e.Name()
		if first, dup := seen[key]; dup {
			where := e.Repository()
			if where == "" {
				where = "this file"
			}
			root.add("services[%d]: %s is already listed for %s (services[%d])", i, e.Name(), where, first)
			continue
		}
		seen[key] = i
	}
}

// claim is a service that wants something: an image name, or a field in the
// GitOps repository.
type claim struct {
	index      int
	repository string
	name       string
}

// checkCollisions refuses two services, of different repositories, that would
// push the same image or write the same field in the GitOps repository, in an
// environment they both deliver to: the one delivered last would overwrite
// the other's. The same name in two repositories is fine while they don't:
// they differ in an environment, a domain, a registry, or their values.
func checkCollisions(f *File, root object) {
	images, fields := map[string]claim{}, map[string]claim{}
	say := func(held map[string]claim, key string, me claim, what, env string) {
		other, taken := held[key]
		if !taken {
			held[key] = me
			return
		}
		if other.repository == me.repository && other.name == me.name {
			return // the same service, in another environment
		}
		root.add("services[%d] (%s/%s) and services[%d] (%s/%s) both %s in %s: give one of them another name, or its own values or registry",
			me.index, me.repository, me.name, other.index, other.repository, other.name, what, env)
	}
	for i, raw := range f.Services {
		e := f.WithDefaults(raw)
		me := claim{i, e.Repository(), e.Name()}
		for _, name := range f.EnvironmentsOf(e) {
			env := Environment{Name: name}
			if declared := f.environment(name); declared != nil {
				env = *declared
			}
			image := RegistryFor(env, e) + "/" + Key(e.Name(), env.Domain)
			say(images, image, me, "push the image "+Key(e.Name(), env.Domain), name)
			if !e.Writes() {
				continue
			}
			if t, err := f.TargetFor(env, e); err == nil {
				say(fields, t.Path+"\x00"+t.Key, me, fmt.Sprintf("write %s in %s", t.Key, t.Path), name)
			}
		}
	}
}
