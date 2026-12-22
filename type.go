package yang

// BuiltinKind identifies a YANG builtin type.
type BuiltinKind uint8

const (
	BuiltinBinary BuiltinKind = iota + 1
	BuiltinBoolean
	BuiltinEmpty
	BuiltinInt8
	BuiltinInt16
	BuiltinInt32
	BuiltinInt64
	BuiltinString
	BuiltinUint8
	BuiltinUint16
	BuiltinUint32
	BuiltinUint64
)

// builtinTypes holds the builtin types that are complete without substatements.
var builtinTypes = map[string]BuiltinKind{
	"binary":  BuiltinBinary,
	"boolean": BuiltinBoolean,
	"empty":   BuiltinEmpty,
	"int8":    BuiltinInt8,
	"int16":   BuiltinInt16,
	"int32":   BuiltinInt32,
	"int64":   BuiltinInt64,
	"string":  BuiltinString,
	"uint8":   BuiltinUint8,
	"uint16":  BuiltinUint16,
	"uint32":  BuiltinUint32,
	"uint64":  BuiltinUint64,
}

// Type is the type of a leaf. It is immutable.
type Type struct {
	kind BuiltinKind
}

func (t *Type) BuiltinKind() BuiltinKind { return t.kind }
