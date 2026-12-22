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
// "/module-a:system/hostname". An unqualified first segment is accepted if one
// module matches and is an *AmbiguousPathError if several do. An unqualified
// later segment belongs to its parent's module.
func (s *Schema) FindDataPath(path string) (Node, error) {
	rest, ok := strings.CutPrefix(path, "/")
	if !ok {
		return nil, fmt.Errorf("path %q does not start with \"/\"", path)
	}

	var found Node
	siblings := s.roots
	for _, segment := range strings.Split(rest, "/") {
		modules := s.modules
		moduleName, local, qualified := strings.Cut(segment, ":")
		if qualified {
			module := s.Module(moduleName)
			if module == nil {
				return nil, fmt.Errorf("path %q: unknown module %q", path, moduleName)
			}
			modules = []*Module{module}
		} else {
			local = segment
			if found != nil {
				modules = []*Module{found.Module()}
			}
		}

		matches := siblings.find(modules, local)
		switch len(matches) {
		case 0:
			return nil, fmt.Errorf("path %q: no node %q", path, segment)
		case 1:
			found = matches[0]
		default:
			return nil, &AmbiguousPathError{Path: path, Segment: segment, Candidates: matches}
		}
		siblings = nil
		if container, ok := found.(*Container); ok {
			siblings = container.children
		}
	}
	return found, nil
}

// AmbiguousPathError reports an unqualified first path segment that matches
// top-level nodes of more than one module.
type AmbiguousPathError struct {
	Path       string
	Segment    string
	Candidates []Node // in schema set order
}

func (e *AmbiguousPathError) Error() string {
	names := make([]string, len(e.Candidates))
	for i, candidate := range e.Candidates {
		names[i] = candidate.QualifiedName()
	}
	return fmt.Sprintf("path %q: segment %q is ambiguous: %s", e.Path, e.Segment, strings.Join(names, ", "))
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
