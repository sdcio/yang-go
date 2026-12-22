package yang

import (
	"fmt"
	"strings"
)

// Schema is the result of a successful compilation. It is immutable.
type Schema struct {
	modules []*Module
	roots   children
}

// Module returns the module with the given name, or nil.
func (s *Schema) Module(name string) *Module {
	for _, m := range s.modules {
		if m.name == name {
			return m
		}
	}
	return nil
}

// FindDataPath finds a node by its RFC 7951 path, such as
// "/module-a:system/hostname". The first segment must be qualified with a
// module name; an unqualified later segment belongs to its parent's module.
func (s *Schema) FindDataPath(path string) (Node, error) {
	rest, ok := strings.CutPrefix(path, "/")
	if !ok {
		return nil, fmt.Errorf("path %q does not start with \"/\"", path)
	}

	var found Node
	siblings := s.roots
	for _, segment := range strings.Split(rest, "/") {
		moduleName, local, qualified := strings.Cut(segment, ":")
		var module *Module
		switch {
		case qualified:
			module = s.Module(moduleName)
			if module == nil {
				return nil, fmt.Errorf("path %q: unknown module %q", path, moduleName)
			}
		case found == nil:
			return nil, fmt.Errorf("path %q: first segment %q has no module name", path, segment)
		default:
			local = segment
			module = found.Module()
		}

		next, ok := siblings[childKey{module.namespace, local}]
		if !ok {
			return nil, fmt.Errorf("path %q: no node %q", path, segment)
		}
		found = next
		siblings = nil
		if container, ok := next.(*Container); ok {
			siblings = container.children
		}
	}
	return found, nil
}

// Module is a compiled YANG module. It is immutable and is not itself a Node.
type Module struct {
	name      string
	namespace string
	prefix    string
}

func (m *Module) Name() string      { return m.name }
func (m *Module) Namespace() string { return m.namespace }

// Prefix returns the prefix the module declares for itself.
func (m *Module) Prefix() string { return m.prefix }
