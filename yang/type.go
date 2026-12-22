package yang

// BuiltinKind identifies a YANG builtin type.
type BuiltinKind uint8

const (
	BuiltinBinary BuiltinKind = iota + 1
	BuiltinBits
	BuiltinBoolean
	BuiltinDecimal64
	BuiltinEmpty
	BuiltinEnumeration
	BuiltinIdentityRef
	BuiltinInstanceIdentifier
	BuiltinInt8
	BuiltinInt16
	BuiltinInt32
	BuiltinInt64
	BuiltinLeafRef
	BuiltinString
	BuiltinUint8
	BuiltinUint16
	BuiltinUint32
	BuiltinUint64
	BuiltinUnion
)

var builtinTypes = map[string]BuiltinKind{
	"binary":              BuiltinBinary,
	"bits":                BuiltinBits,
	"boolean":             BuiltinBoolean,
	"decimal64":           BuiltinDecimal64,
	"empty":               BuiltinEmpty,
	"enumeration":         BuiltinEnumeration,
	"identityref":         BuiltinIdentityRef,
	"instance-identifier": BuiltinInstanceIdentifier,
	"int8":                BuiltinInt8,
	"int16":               BuiltinInt16,
	"int32":               BuiltinInt32,
	"int64":               BuiltinInt64,
	"leafref":             BuiltinLeafRef,
	"string":              BuiltinString,
	"uint8":               BuiltinUint8,
	"uint16":              BuiltinUint16,
	"uint32":              BuiltinUint32,
	"uint64":              BuiltinUint64,
	"union":               BuiltinUnion,
}

// Type is the type of a leaf or leaf-list. It is immutable.
type Type struct {
	kind BuiltinKind
}

// BuiltinKind returns zero for a type that a typedef defines.
func (t *Type) BuiltinKind() BuiltinKind { return t.kind }
