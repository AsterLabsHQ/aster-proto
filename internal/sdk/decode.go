package sdk

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"

	api "github.com/AsterLabsHQ/aster-proto/common/v1"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	pb "google.golang.org/protobuf/reflect/protoreflect"
)

// Convert the HTTP shape to ProtoJSON before passing it to the standard
// decoder. Keep integer tokens intact, even outside the float64 exact range.
func decode(data []byte, out proto.Message) error {
	var value any
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	if !json.Valid(data) {
		return errors.New("invalid HTTP JSON")
	}
	if err := dec.Decode(&value); err != nil {
		return err
	}
	obj, _, err := object(out.ProtoReflect().Descriptor(), value, 0)
	if err != nil {
		return err
	}
	b, err := json.Marshal(obj)
	if err != nil {
		return err
	}
	return (protojson.UnmarshalOptions{DiscardUnknown: true}).Unmarshal(b, out)
}

func object(d pb.MessageDescriptor, value any, depth int) (any, int, error) {
	if depth > 100 {
		return nil, 0, errors.New("response nesting too deep")
	}
	if d.FullName() == "google.protobuf.Value" {
		return value, 1, nil
	}
	fields := d.Fields()
	wrap := func(f pb.FieldDescriptor, v any) map[string]any { return map[string]any{f.JSONName(): v} }
	switch model(d).GetLayout() {
	case api.Layout_VALUE:
		f := fields.Get(0)
		v, score, err := convert(f, value, depth)
		return wrap(f, v), score, err
	case api.Layout_ONE_OF, api.Layout_ANY_OF, api.Layout_TYPE_SET:
		// Prefer exact const matches, then the variant with the most known
		// properties. Break ties in declaration order, as with anyOf.
		var best any
		high := 0
		for i := 0; i < fields.Len(); i++ {
			f := fields.Get(i)
			v, score, err := convert(f, value, depth)
			if err == nil && score > high {
				best, high = wrap(f, v), score
			}
		}
		if high == 0 {
			return nil, 0, fmt.Errorf("no matching variant for %s", d.FullName())
		}
		return best, high, nil
	}
	src, ok := value.(map[string]any)
	if !ok {
		return nil, 0, fmt.Errorf("expected object for %s", d.FullName())
	}
	dst := map[string]any{}
	score := 1
	for i := 0; i < fields.Len(); i++ {
		f := fields.Get(i)
		key := f.JSONName()
		item, found := src[key]
		if composed(f) {
			item, found = value, true
		}
		if !found {
			continue
		}
		if item == nil && member(f).GetNullable() {
			continue
		}
		if condition := model(d).GetCondition(); condition != nil && member(f).GetConditional() {
			index := 1
			if src[condition.Field] == condition.Equals {
				index = 0
			}
			branch := f.Message().Fields().Get(index)
			v, _, err := convert(branch, item, depth+1)
			if err != nil {
				return nil, 0, err
			}
			dst[key] = wrap(branch, v)
		} else {
			v, weight, err := convert(f, item, depth)
			if err != nil {
				return nil, 0, err
			}
			dst[key] = v
			if weight >= 100 {
				score += 100
			}
		}
		score++
	}
	return dst, score, nil
}

func convert(f pb.FieldDescriptor, value any, depth int) (any, int, error) {
	invalid := fmt.Errorf("invalid response field %s", f.FullName())
	if f.IsMap() {
		src, ok := value.(map[string]any)
		if !ok {
			return nil, 0, invalid
		}
		dst := map[string]any{}
		for key, item := range src {
			v, _, err := leaf(f.MapValue(), item, depth)
			if err != nil {
				return nil, 0, err
			}
			dst[key] = v
		}
		return dst, 1, nil
	}
	if f.IsList() {
		src, ok := value.([]any)
		if !ok {
			return nil, 0, invalid
		}
		items := make([]any, len(src))
		for i, item := range src {
			v, _, err := leaf(f, item, depth)
			if err != nil {
				return nil, 0, err
			}
			items[i] = v
		}
		return items, 1, nil
	}
	return leaf(f, value, depth)
}

func leaf(f pb.FieldDescriptor, value any, depth int) (any, int, error) {
	if f.Message() != nil {
		return object(f.Message(), value, depth+1)
	}
	if member(f).GetNullValue() && value == nil {
		return nil, 1, nil
	}
	if f.Kind() == pb.EnumKind {
		values := f.Enum().Values()
		for i := 1; i < values.Len(); i++ {
			e := values.Get(i)
			if value == spelling(e) {
				return e.Number(), 2, nil
			}
		}
		return nil, 0, fmt.Errorf("unknown enum for %s", f.FullName())
	}
	valid := false
	switch value.(type) {
	case string:
		valid = f.Kind() == pb.StringKind || f.Kind() == pb.BytesKind
	case json.Number:
		valid = f.Kind() == pb.Int64Kind || f.Kind() == pb.DoubleKind
	case bool:
		valid = f.Kind() == pb.BoolKind
	}
	if valid {
		var r rules
		if json.Unmarshal([]byte(member(f).GetRules()), &r) == nil && r.Const != nil {
			b, _ := json.Marshal(value)
			if bytes.Equal(b, r.Const) {
				return value, 100, nil
			}
			return nil, 0, fmt.Errorf("unexpected constant for %s", f.FullName())
		}
		return value, 1, nil
	}
	return nil, 0, fmt.Errorf("wrong JSON type for %s", f.FullName())
}
