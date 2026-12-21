// Package tools is lab 3: typed tool handlers. It turns an ordinary Go function
// into an MCP tool, which is what mcp.AddTool does in the official SDK.
//
// Run: go test -race ./tools
package tools

import (
	"context"
	"encoding/json"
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
	panic("TODO lab 3: SchemaFor")
}

// Validate checks v, a value decoded from JSON into an any, against s. Its
// error must name the offending property: a model reads it and retries.
//
// Decode with json.Decoder.UseNumber so that 1 and 1.5 can be told apart.
func (s *Schema) Validate(v any) error {
	panic("TODO lab 3: Validate")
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

// Registry holds tools. It is safe for concurrent use.
type Registry struct {
	// Add your fields. How do you store handlers whose types all differ?
}

// Add registers a typed handler. It returns an error if the schema of In or
// Out cannot be inferred, or if In is not a struct.
//
// It is a function and not a method because Go methods cannot have type
// parameters of their own. The official AddTool has this shape for the same
// reason.
func Add[In, Out any](r *Registry, t Tool, h func(context.Context, In) (Out, error)) error {
	panic("TODO lab 3: Add")
}

// List returns the tools sorted by name. The spec asks for a stable order so
// that clients and LLM prompt caches can reuse the list.
func (r *Registry) List() []Tool {
	panic("TODO lab 3: List")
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
	panic("TODO lab 3: Call")
}
