package services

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
