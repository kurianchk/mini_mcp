// Package tools is lab 3: typed tool handlers. It turns an ordinary Go function
// into an MCP tool, which is what mcp.AddTool does in the official SDK.
//
// Run: go test -race ./tools
package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"minimcp/wire"
	"reflect"
	"slices"
	"strings"
	"sync"
)

// Schema is the subset of JSON Schema that the labs use.
type Schema struct {
	Type        string             `json:"type,omitempty"`
	Description string             `json:"description,omitempty"`
	Properties  map[string]*Schema `json:"properties,omitempty"`
	Required    []string           `json:"required,omitempty"`
	Items       *Schema            `json:"items,omitempty"`
	// AdditionalProperties is a pointer to false for structs, else nil.
	AdditionalProperties *bool `json:"additionalProperties,omitempty"`
}

// SchemaFor infers the schema of T by reflection.
//
//   - string, bool, integer, float: "string", "boolean", "integer", "number".
//   - Slice: "array" with Items. Struct: "object". Pointer: as its element.
//   - A struct field is named by its json tag. Unexported fields and fields
//     tagged "-" are skipped.
//   - A field is required unless its json tag has omitempty or omitzero.
//   - Required lists fields in declaration order.
//   - The `jsonschema:"..."` tag is the field's description.
//   - Any other kind (chan, func, ...) is an error that names the type.
//
// Embedded structs and recursive types are optional extras.
func SchemaFor[T any]() (*Schema, error) {
	return schemaOf(reflect.TypeFor[T]())
}

func schemaOf(t reflect.Type) (*Schema, error) {
	switch t.Kind() {
	case reflect.String:
		return &Schema{Type: "string"}, nil
	case reflect.Bool:
		return &Schema{Type: "boolean"}, nil
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64, reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return &Schema{Type: "integer"}, nil
	case reflect.Float64, reflect.Float32:
		return &Schema{Type: "number"}, nil
	case reflect.Struct:
		no := false
		s := &Schema{Type: "object", Properties: map[string]*Schema{}, AdditionalProperties: &no}
		for i := range t.NumField() {
			f := t.Field(i)
			tag := f.Tag.Get("json")
			if !f.IsExported() || tag == "-" {
				continue
			}
			parts := strings.Split(tag, ",")
			name, options := parts[0], parts[1:]
			if name == "" {
				name = f.Name
			}
			sub, err := schemaOf(f.Type)
			if err != nil {
				return nil, fmt.Errorf("field %s:%w", f.Name, err)
			}
			sub.Description = f.Tag.Get("jsonschema")
			s.Properties[name] = sub
			optional := slices.Contains(options, "omitempty") || slices.Contains(options, "omitzero")
			if !optional {
				s.Required = append(s.Required, name)
			}
		}

		return s, nil
	case reflect.Pointer:
		return schemaOf(t.Elem())
	case reflect.Slice:
		elems, err := schemaOf(t.Elem())
		if err != nil {
			return nil, err
		}
		return &Schema{Type: "array", Items: elems}, nil
	default:
		return nil, fmt.Errorf("unsupourted type %s", t)
	}

}

// Validate checks v, a value decoded from JSON into an any, against s. Its
// error must name the offending property: a model reads it and retries.
//
// Decode with json.Decoder.UseNumber so that 1 and 1.5 can be told apart.
func (s *Schema) Validate(v any) error {
	switch s.Type {
	case "boolean":
		if _, ok := v.(bool); !ok {
			return fmt.Errorf("want boolean got %T", v)
		}
	case "string":
		if _, ok := v.(string); !ok {
			return fmt.Errorf("want string got %T", v)
		}
	case "number":
		_, ok := v.(json.Number)
		if !ok {
			return fmt.Errorf("want number got %T", v)
		}

	case "integer":
		n, ok := v.(json.Number)
		if !ok {
			return fmt.Errorf("want integer got %T", v)
		}
		_, err := n.Int64()
		if err != nil {
			return fmt.Errorf("want integer got %s", n)
		}

	case "array":
		list, ok := v.([]any)
		if !ok {
			return fmt.Errorf("want array got %T", v)
		}
		for _, item := range list {
			var err_string string
			err := s.Items.Validate(item)
			if err != nil {
				err_string = err_string + fmt.Sprintf("%v", err)
			}
			if err_string != "" {
				return fmt.Errorf("%s", err_string)
			}
		}

	case "object":
		obj, ok := v.(map[string]any)
		if !ok {
			return fmt.Errorf(" want object got %T", v)
		}
		for _, name := range s.Required {
			if _, ok := obj[name]; !ok {
				return fmt.Errorf("missing property %q", name)
			}
		}
		for name, value := range obj {
			sub, ok := s.Properties[name]
			if !ok {
				return fmt.Errorf("unknown property %q", name)
			}
			if err := sub.Validate(value); err != nil {
				return fmt.Errorf("property %q: %w", name, err)
			}
		}

	}
	return nil
}

// Tool describes a tool. Add fills in the schemas.
type Tool struct {
	Name         string  `json:"name"`
	Description  string  `json:"description,omitempty"`
	InputSchema  *Schema `json:"inputSchema"`
	OutputSchema *Schema `json:"outputSchema,omitempty"`
}

// Text is a text content block. Type is always "text".
type Text struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

// Result is the result of tools/call.
type Result struct {
	Content           []Text          `json:"content"`
	StructuredContent json.RawMessage `json:"structuredContent,omitempty"`
	IsError           bool            `json:"isError,omitempty"`
}
type entry struct {
	tool Tool
	call func(ctx context.Context, args json.RawMessage) (*Result, error)
}

// Registry holds tools. It is safe for concurrent use.
type Registry struct {
	// Add your fields. How do you store handlers whose types all differ?
	mu    sync.Mutex
	tools map[string]entry
}

// Add registers a typed handler. It returns an error if the schema of In or
// Out cannot be inferred, or if In is not a struct.
//
// It is a function and not a method because Go methods cannot have type
// parameters of their own. The official AddTool has this shape for the same
// reason.
func Add[In, Out any](r *Registry, t Tool, h func(context.Context, In) (Out, error)) error {
	in, err := SchemaFor[In]()
	if err != nil {
		return fmt.Errorf("tool %q input: %w", t.Name, err)
	}
	if in.Type != "object" {
		return fmt.Errorf("tool %q type must be object got %s", t.Name, in.Type)
	}
	t.InputSchema = in
	out, err := SchemaFor[Out]()
	if err != nil {
		return fmt.Errorf("tool %q output: %w", t.Name, err)
	}
	t.OutputSchema = out
	call := func(ctx context.Context, args json.RawMessage) (*Result, error) {
		if len(args) == 0 || string(args) == "null" {
			args = json.RawMessage("{}")
		}
		dec := json.NewDecoder(bytes.NewReader(args))
		dec.UseNumber()
		var v any
		if err := dec.Decode(&v); err != nil {
			return toolError(err), nil
		}
		if err := in.Validate(v); err != nil {
			return toolError(err), nil
		}
		var input In
		if err := json.Unmarshal(args, &input); err != nil {
			return toolError(err), nil
		}
		output, err := h(ctx, input)
		if err != nil {
			var werr *wire.Error
			if errors.As(err, &werr) {
				return nil, werr
			}
			return toolError(err), nil
		}
		data, err := json.Marshal(output)
		if err != nil {
			return nil, err
		}
		return &Result{Content: []Text{{Type: "text", Text: string(data)}}, StructuredContent: data}, nil

	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.tools == nil {
		r.tools = make(map[string]entry)
	}
	r.tools[t.Name] = entry{tool: t, call: call}
	return nil
}

// List returns the tools sorted by name. The spec asks for a stable order so
// that clients and LLM prompt caches can reuse the list.
func (r *Registry) List() []Tool {
	r.mu.Lock()
	defer r.mu.Unlock()
	list := make([]Tool, 0, len(r.tools))
	for _, e := range r.tools {
		list = append(list, e.tool)
	}
	slices.SortFunc(list, func(a, b Tool) int { return strings.Compare(a.Name, b.Name) })
	return list
}

// Call runs a tool. There are two kinds of failure, and they must not be mixed:
//
//   - Protocol error, returned as a *wire.Error: an unknown tool
//     (CodeInvalidParams), or a handler that itself returned a *wire.Error.
//   - Tool error, returned as a Result with IsError set and the message in
//     Content: invalid arguments, or any other handler error. The model sees
//     this one and can correct itself.
//
// Absent or null args mean {}. On success StructuredContent holds the output
// and Content holds the same JSON as text, for clients that predate it.
func (r *Registry) Call(ctx context.Context, name string, args json.RawMessage) (*Result, error) {
	r.mu.Lock()
	e, ok := r.tools[name]
	r.mu.Unlock()
	if !ok {
		return nil, &wire.Error{Code: wire.CodeInvalidParams, Message: fmt.Sprintf("unkonw tool %q", name)}
	}
	return e.call(ctx, args)
}
func toolError(err error) *Result {
	return &Result{Content: []Text{{Type: "text", Text: err.Error()}}, IsError: true}
}
