package fsutil

import (
	"bytes"
	"encoding/json"
	"reflect"
	"strings"
)

// Extras are the JSON fields of a state file that this binary does not
// know: written by a newer binary, they must survive this one's saves, so
// that rolling back and forward again loses nothing.
//
// They are collected per object: the top level, every nested struct, and
// every element of a slice of structs that has a string "id" (or "name")
// field, matched by that key on the way out.
type Extras struct {
	fields map[string]json.RawMessage
	kids   map[string]*Extras
	elems  map[string]map[string]*Extras
}

// CollectExtras returns the fields of data that the Go type of v does not
// declare, or nil when there are none (the usual case).
func CollectExtras(data []byte, v any) *Extras {
	return collect(data, reflect.TypeOf(v))
}

// Merge puts the extras back into data, the JSON of the same type, and
// returns it indented. With no extras it returns data unchanged.
func (e *Extras) Merge(data []byte) ([]byte, error) {
	if e == nil {
		return data, nil
	}
	out, err := e.merge(data)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	if err := json.Indent(&buf, out, "", "  "); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

var (
	unmarshalerT = reflect.TypeOf((*json.Unmarshaler)(nil)).Elem()
	marshalerT   = reflect.TypeOf((*json.Marshaler)(nil)).Elem()
)

func deref(t reflect.Type) reflect.Type {
	for t != nil && t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	return t
}

// object: a struct the encoder walks field by field (not time.Time and
// the like, which encode themselves).
func object(t reflect.Type) bool {
	t = deref(t)
	if t == nil || t.Kind() != reflect.Struct {
		return false
	}
	p := reflect.PointerTo(t)
	return !t.Implements(unmarshalerT) && !p.Implements(unmarshalerT) && !t.Implements(marshalerT) && !p.Implements(marshalerT)
}

// fieldsOf maps the JSON names of t's fields to their types, embedded
// structs flattened as encoding/json does.
func fieldsOf(t reflect.Type) map[string]reflect.Type {
	out := map[string]reflect.Type{}
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		tag := f.Tag.Get("json")
		if tag == "-" {
			continue
		}
		name, _, _ := strings.Cut(tag, ",")
		if f.Anonymous && name == "" && object(f.Type) {
			for k, v := range fieldsOf(deref(f.Type)) {
				if _, ok := out[k]; !ok {
					out[k] = v
				}
			}
			continue
		}
		if !f.IsExported() {
			continue
		}
		if name == "" {
			name = f.Name
		}
		out[name] = f.Type
	}
	return out
}

func lookup(known map[string]reflect.Type, k string) (reflect.Type, bool) {
	if t, ok := known[k]; ok {
		return t, true
	}
	for n, t := range known { // encoding/json matches names case-insensitively
		if strings.EqualFold(n, k) {
			return t, true
		}
	}
	return nil, false
}

func collect(data []byte, t reflect.Type) *Extras {
	if !object(t) {
		return nil
	}
	var m map[string]json.RawMessage
	if json.Unmarshal(data, &m) != nil {
		return nil
	}
	known := fieldsOf(deref(t))
	e := &Extras{}
	for k, v := range m {
		ft, ok := lookup(known, k)
		switch {
		case !ok:
			if e.fields == nil {
				e.fields = map[string]json.RawMessage{}
			}
			e.fields[k] = v
		case object(ft):
			if kid := collect(v, ft); kid != nil {
				if e.kids == nil {
					e.kids = map[string]*Extras{}
				}
				e.kids[k] = kid
			}
		case deref(ft).Kind() == reflect.Slice && object(deref(ft).Elem()):
			var list []json.RawMessage
			if json.Unmarshal(v, &list) != nil {
				continue
			}
			for _, el := range list {
				key := elemKey(el)
				if key == "" {
					continue
				}
				if kid := collect(el, deref(ft).Elem()); kid != nil {
					if e.elems == nil {
						e.elems = map[string]map[string]*Extras{}
					}
					if e.elems[k] == nil {
						e.elems[k] = map[string]*Extras{}
					}
					e.elems[k][key] = kid
				}
			}
		}
	}
	if e.fields == nil && e.kids == nil && e.elems == nil {
		return nil
	}
	return e
}

func elemKey(el json.RawMessage) string {
	var k struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	if json.Unmarshal(el, &k) != nil {
		return ""
	}
	if k.ID != "" {
		return "id:" + k.ID
	}
	if k.Name != "" {
		return "name:" + k.Name
	}
	return ""
}

func (e *Extras) merge(data []byte) ([]byte, error) {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(data, &m); err != nil || m == nil {
		return data, err
	}
	for k, v := range e.fields {
		if _, ok := m[k]; !ok {
			m[k] = v
		}
	}
	for k, kid := range e.kids {
		if v, ok := m[k]; ok {
			nv, err := kid.merge(v)
			if err != nil {
				return nil, err
			}
			m[k] = nv
		}
	}
	for k, byKey := range e.elems {
		v, ok := m[k]
		if !ok {
			continue
		}
		var list []json.RawMessage
		if json.Unmarshal(v, &list) != nil {
			continue
		}
		for i, el := range list {
			if kid := byKey[elemKey(el)]; kid != nil {
				nv, err := kid.merge(el)
				if err != nil {
					return nil, err
				}
				list[i] = nv
			}
		}
		nv, err := json.Marshal(list)
		if err != nil {
			return nil, err
		}
		m[k] = nv
	}
	return json.Marshal(m)
}
