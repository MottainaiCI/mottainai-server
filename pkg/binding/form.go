/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package binding

import (
	"fmt"
	"mime/multipart"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"unicode"
)

var (
	fileHeaderType    = reflect.TypeOf((*multipart.FileHeader)(nil))
	fileHeaderSlcType = reflect.TypeOf([]*multipart.FileHeader(nil))
)

// FormName returns the name of the field in the forms and in the query:
// the tag form, the tag json or the snake case of the field name (like
// the go-macaron binding).
func FormName(f reflect.StructField) string {
	if n := strings.Split(f.Tag.Get("form"), ",")[0]; n != "" {
		return n
	}
	if n := strings.Split(f.Tag.Get("json"), ",")[0]; n != "" {
		return n
	}
	return snakeCase(f.Name)
}

func snakeCase(s string) string {
	var b strings.Builder
	runes := []rune(s)
	for i, r := range runes {
		if unicode.IsUpper(r) {
			if i > 0 && (unicode.IsLower(runes[i-1]) ||
				(i+1 < len(runes) && unicode.IsLower(runes[i+1]))) {
				b.WriteByte('_')
			}
			b.WriteRune(unicode.ToLower(r))
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// BindValues binds the values of a form (or of a query) and the files in
// the struct pointed by target.
func BindValues(target interface{}, values map[string][]string, files map[string][]*multipart.FileHeader) error {
	if len(values) == 0 && len(files) == 0 {
		return nil
	}
	v := reflect.ValueOf(target)
	if v.Kind() != reflect.Ptr || v.IsNil() {
		return fmt.Errorf("binding: target must be a non nil pointer")
	}
	v = v.Elem()
	if v.Kind() != reflect.Struct {
		return fmt.Errorf("binding: target must be a pointer to struct")
	}
	return bindStruct(v, values, files)
}

func bindStruct(v reflect.Value, values map[string][]string, files map[string][]*multipart.FileHeader) error {
	t := v.Type()
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		fv := v.Field(i)
		if !f.IsExported() || !fv.CanSet() {
			continue
		}
		if f.Tag.Get("form") == "-" {
			continue
		}
		if f.Anonymous && fv.Kind() == reflect.Struct {
			if err := bindStruct(fv, values, files); err != nil {
				return err
			}
			continue
		}
		if f.Anonymous && fv.Kind() == reflect.Ptr && fv.Type().Elem().Kind() == reflect.Struct {
			// Embedded pointer (e.g. *Task): allocated when nil.
			if fv.IsNil() {
				fv.Set(reflect.New(fv.Type().Elem()))
			}
			if err := bindStruct(fv.Elem(), values, files); err != nil {
				return err
			}
			continue
		}
		name := FormName(f)

		switch fv.Type() {
		case fileHeaderType:
			if fh := files[name]; len(fh) > 0 {
				fv.Set(reflect.ValueOf(fh[0]))
			}
			continue
		case fileHeaderSlcType:
			if fh := files[name]; len(fh) > 0 {
				fv.Set(reflect.ValueOf(fh))
			}
			continue
		}

		vals, ok := values[name]
		if !ok {
			// Arrays as name[] (jQuery style).
			vals, ok = values[name+"[]"]
		}
		if !ok || len(vals) == 0 {
			continue
		}
		if err := setField(fv, vals); err != nil {
			return fmt.Errorf("invalid value for %s: %w", name, err)
		}
	}
	return nil
}

// FormValueUnmarshaler is implemented by the types parsed from the text
// of a form value (e.g. a list as JSON).
type FormValueUnmarshaler interface {
	UnmarshalFormValue(string) error
}

// FormDecoder parses the text of a form value in the value pointed by
// target.
type FormDecoder func(text string, target interface{}) error

var (
	formDecodersMutex sync.RWMutex
	formDecoders      = map[reflect.Type]FormDecoder{}
)

// RegisterFormDecoder registers the decoder of the form values of the
// type t (and of *t): it's used for the types of other packages that
// can't implement FormValueUnmarshaler (e.g. the specfile of
// tar-formers as YAML/JSON text).
func RegisterFormDecoder(t reflect.Type, d FormDecoder) {
	formDecodersMutex.Lock()
	defer formDecodersMutex.Unlock()
	formDecoders[t] = d
}

func formDecoder(t reflect.Type) FormDecoder {
	formDecodersMutex.RLock()
	defer formDecodersMutex.RUnlock()
	return formDecoders[t]
}

func setField(fv reflect.Value, vals []string) error {
	if fv.Kind() == reflect.Ptr {
		if d := formDecoder(fv.Type().Elem()); d != nil {
			if strings.TrimSpace(vals[0]) == "" {
				return nil
			}
			p := reflect.New(fv.Type().Elem())
			if err := d(vals[0], p.Interface()); err != nil {
				return err
			}
			fv.Set(p)
			return nil
		}
	} else if d := formDecoder(fv.Type()); d != nil && fv.CanAddr() {
		if strings.TrimSpace(vals[0]) == "" {
			return nil
		}
		return d(vals[0], fv.Addr().Interface())
	}
	if fv.Kind() == reflect.Ptr {
		if _, ok := reflect.New(fv.Type().Elem()).Interface().(FormValueUnmarshaler); ok {
			if strings.TrimSpace(vals[0]) == "" {
				return nil
			}
			p := reflect.New(fv.Type().Elem())
			if err := p.Interface().(FormValueUnmarshaler).UnmarshalFormValue(vals[0]); err != nil {
				return err
			}
			fv.Set(p)
			return nil
		}
	} else if fv.CanAddr() {
		if u, ok := fv.Addr().Interface().(FormValueUnmarshaler); ok {
			return u.UnmarshalFormValue(vals[0])
		}
	}
	if fv.Kind() == reflect.Slice && fv.Type().Elem().Kind() != reflect.Uint8 {
		s := reflect.MakeSlice(fv.Type(), len(vals), len(vals))
		for i, val := range vals {
			if err := setValue(s.Index(i), val); err != nil {
				return err
			}
		}
		fv.Set(s)
		return nil
	}
	if fv.Kind() == reflect.Ptr {
		p := reflect.New(fv.Type().Elem())
		if err := setValue(p.Elem(), vals[0]); err != nil {
			return err
		}
		fv.Set(p)
		return nil
	}
	return setValue(fv, vals[0])
}

func setValue(fv reflect.Value, val string) error {
	switch fv.Kind() {
	case reflect.String:
		fv.SetString(val)
	case reflect.Bool:
		if val == "" || val == "on" {
			fv.SetBool(val == "on")
			return nil
		}
		b, err := strconv.ParseBool(val)
		if err != nil {
			return err
		}
		fv.SetBool(b)
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		if val == "" {
			return nil
		}
		n, err := strconv.ParseInt(val, 10, fv.Type().Bits())
		if err != nil {
			return err
		}
		fv.SetInt(n)
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		if val == "" {
			return nil
		}
		n, err := strconv.ParseUint(val, 10, fv.Type().Bits())
		if err != nil {
			return err
		}
		fv.SetUint(n)
	case reflect.Float32, reflect.Float64:
		if val == "" {
			return nil
		}
		n, err := strconv.ParseFloat(val, fv.Type().Bits())
		if err != nil {
			return err
		}
		fv.SetFloat(n)
	case reflect.Slice:
		if fv.Type().Elem().Kind() == reflect.Uint8 {
			fv.SetBytes([]byte(val))
		}
	default:
		// Maps, structs and interfaces aren't bound from a form.
	}
	return nil
}
