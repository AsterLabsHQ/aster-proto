// Package sdk implements the HTTP representation described by Aster's custom
// options. It imports only common/v1, never a gateway-specific package.
package sdk

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"unicode/utf8"

	api "github.com/AsterLabsHQ/aster-proto/common/v1"
	"google.golang.org/protobuf/proto"
	pb "google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"
	"google.golang.org/protobuf/types/known/structpb"
)

func model(d pb.MessageDescriptor) *api.Model {
	return proto.GetExtension(d.Options(), api.E_Model).(*api.Model)
}
func member(f pb.FieldDescriptor) *api.JsonField {
	return proto.GetExtension(f.Options(), api.E_Member).(*api.JsonField)
}
func spelling(e pb.EnumValueDescriptor) string {
	return proto.GetExtension(e.Options(), api.E_Spelling).(string)
}
func composed(f pb.FieldDescriptor) bool {
	return member(f).GetBase() || member(f).GetAllOf() != 0
}

type rules struct {
	MinLength, MaxLength, MinItems, MaxItems *int
	Minimum, Maximum                         *float64
	Pattern                                  string
	Const                                    json.RawMessage
	UniqueItems                              bool
}

func check(value any, raw string) string {
	if raw == "" || value == nil {
		return ""
	}
	var r rules
	if json.Unmarshal([]byte(raw), &r) != nil {
		return "malformed constraint"
	}
	if r.Const != nil {
		b, _ := json.Marshal(value)
		if string(b) != string(r.Const) {
			return "const"
		}
	}
	switch v := value.(type) {
	case string:
		length := utf8.RuneCountInString(v)
		if r.MinLength != nil && length < *r.MinLength {
			return "minLength"
		}
		if r.MaxLength != nil && length > *r.MaxLength {
			return "maxLength"
		}
		if r.Pattern != "" {
			// JSON Schema patterns outside RE2 remain server-side checks.
			if re, err := regexp.Compile(r.Pattern); err == nil && !re.MatchString(v) {
				return "pattern"
			}
		}
	case int64, float64:
		n, ok := value.(float64)
		if !ok {
			n = float64(value.(int64))
		}
		if r.Minimum != nil && n < *r.Minimum {
			return "minimum"
		}
		if r.Maximum != nil && n > *r.Maximum {
			return "maximum"
		}
	case []any:
		if r.MinItems != nil && len(v) < *r.MinItems {
			return "minItems"
		}
		if r.MaxItems != nil && len(v) > *r.MaxItems {
			return "maxItems"
		}
		if r.UniqueItems {
			seen := make(map[string]bool, len(v))
			for _, item := range v {
				encoded, _ := json.Marshal(item)
				if seen[string(encoded)] {
					return "uniqueItems"
				}
				seen[string(encoded)] = true
			}
		}
	}
	return ""
}

// Scalar aliases such as Id do not create a protobuf dependency on their
// schema. Consult the original type only when linked by this consumer.
func aliasRules(f pb.FieldDescriptor) string {
	name := member(f).GetAlias()
	if name == "" {
		return ""
	}
	for _, prefix := range []pb.FullName{f.ParentFile().Package(), "aster.common.v1"} {
		d, err := protoregistry.GlobalFiles.FindDescriptorByName(prefix.Append(pb.Name(name)))
		if m, ok := d.(pb.MessageDescriptor); err == nil && ok && m.Fields().Len() == 1 {
			return member(m.Fields().Get(0)).GetRules()
		}
	}
	return ""
}

type projection struct {
	validate bool
	failures []error
}

func (p *projection) fail(path, rule string) {
	if rule != "" {
		p.failures = append(p.failures, fmt.Errorf("%s: %s", path, rule))
	}
}

// Validate checks HTTP presence and local field constraints. It deliberately
// does not infer authorization or attempt full JSON Schema validation.
func Validate(in proto.Message, requiredBody, all bool) error {
	p := projection{validate: true}
	p.message(in.ProtoReflect(), "request", 0, requiredBody)
	if !all && len(p.failures) > 0 {
		return p.failures[0]
	}
	return errors.Join(p.failures...)
}

func (p *projection) message(m pb.Message, path string, depth int, requiredBody bool) any {
	if !m.IsValid() {
		p.fail(path, "nil message")
		return nil
	}
	if depth > 100 {
		p.fail(path, "maximum depth exceeded")
		return nil
	}
	if v, ok := m.Interface().(*structpb.Value); ok {
		return v.AsInterface()
	}
	d := m.Descriptor()
	layout := model(d).GetLayout()
	fields := d.Fields()
	obj := map[string]any{}
	for i := 0; i < fields.Len(); i++ {
		f := fields.Get(i)
		meta := member(f)
		key := f.JSONName()
		fieldPath := path + "." + key
		required := meta.GetRequired() != 0 || meta.GetParameter().GetRequired() || (requiredBody && f.Name() == "body") || layout == api.Layout_VALUE
		if !m.Has(f) {
			if !required {
				continue
			}
			if meta.GetNullable() {
				obj[key] = nil
				continue
			}
			if !f.IsList() && !f.IsMap() {
				if p.validate {
					p.fail(fieldPath, "required")
				}
				continue
			}
		}
		v := p.field(f, m.Get(f), fieldPath, depth)
		if p.validate {
			p.fail(fieldPath, check(v, meta.GetRules()))
			p.fail(fieldPath, check(v, aliasRules(f)))
		}
		if layout != api.Layout_OBJECT {
			return v
		}
		if composed(f) {
			if fields.Len() == 1 {
				return v
			}
			if members, ok := v.(map[string]any); ok {
				for k, item := range members {
					obj[k] = item
				}
			} else {
				p.fail(fieldPath, "expected composed object")
			}
		} else {
			obj[key] = v
		}
	}
	if layout != api.Layout_OBJECT {
		if layout != api.Layout_VALUE {
			p.fail(path, "missing variant")
		}
		return nil
	}
	return obj
}

func (p *projection) field(f pb.FieldDescriptor, v pb.Value, path string, depth int) any {
	if f.IsMap() {
		obj := map[string]any{}
		v.Map().Range(func(k pb.MapKey, item pb.Value) bool {
			value := p.scalar(f.MapValue(), item, path, depth)
			if p.validate {
				p.fail(path, check(value, member(f).GetItemRules()))
			}
			obj[k.String()] = value
			return true
		})
		return obj
	}
	if f.IsList() {
		list := v.List()
		values := make([]any, list.Len())
		for i := range values {
			values[i] = p.scalar(f, list.Get(i), fmt.Sprintf("%s[%d]", path, i), depth)
			if p.validate {
				p.fail(path, check(values[i], member(f).GetItemRules()))
			}
		}
		return values
	}
	return p.scalar(f, v, path, depth)
}

func (p *projection) scalar(f pb.FieldDescriptor, v pb.Value, path string, depth int) any {
	if f.Message() != nil {
		return p.message(v.Message(), path, depth+1, false)
	}
	if f.Kind() == pb.EnumKind {
		if member(f).GetNullValue() {
			return nil
		}
		e := f.Enum().Values().ByNumber(v.Enum())
		if e == nil || e.Number() == 0 {
			p.fail(path, "invalid enum")
			return nil
		}
		return spelling(e)
	}
	return v.Interface()
}
