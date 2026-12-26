package bidi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/big"
)

type Target struct {
	Context string `json:"context,omitempty"`
	Sandbox string `json:"sandbox,omitempty"`
	Realm   string `json:"realm,omitempty"`
}
type Serialization struct {
	MaxObjectDepth    *int   `json:"maxObjectDepth,omitempty"`
	MaxDOMDepth       *int   `json:"maxDomDepth,omitempty"`
	IncludeShadowTree string `json:"includeShadowTree,omitempty"`
}
type ScriptOptions struct {
	Target          Target         `json:"target"`
	AwaitPromise    bool           `json:"awaitPromise"`
	ResultOwnership string         `json:"resultOwnership,omitempty"`
	Serialization   *Serialization `json:"serializationOptions,omitempty"`
	UserActivation  bool           `json:"userActivation,omitempty"`
}
type Evaluation struct {
	ScriptOptions
	Expression string `json:"expression"`
}
type Function struct {
	ScriptOptions
	FunctionDeclaration string `json:"functionDeclaration"`
	Arguments           []any  `json:"arguments,omitempty"`
	This                any    `json:"this,omitempty"`
}
type Preload struct {
	FunctionDeclaration string   `json:"functionDeclaration"`
	Arguments           []any    `json:"arguments,omitempty"`
	Contexts            []string `json:"contexts,omitempty"`
	UserContexts        []string `json:"userContexts,omitempty"`
	Sandbox             string   `json:"sandbox,omitempty"`
}
type RemoteValue struct {
	Type       string          `json:"type,omitempty"`
	Value      json.RawMessage `json:"value,omitempty"`
	Handle     string          `json:"handle,omitempty"`
	SharedID   string          `json:"sharedId,omitempty"`
	InternalID string          `json:"internalId,omitempty"`
}
type ScriptResult struct {
	Type      string      `json:"type"`
	Realm     string      `json:"realm"`
	Result    RemoteValue `json:"result"`
	Exception *Exception  `json:"exceptionDetails"`
}
type Exception struct {
	Text         string          `json:"text"`
	LineNumber   int             `json:"lineNumber"`
	ColumnNumber int             `json:"columnNumber"`
	Exception    RemoteValue     `json:"exception"`
	StackTrace   json.RawMessage `json:"stackTrace"`
}

func (e *Exception) Error() string { return e.Text }
func (c *Client) script(ctx context.Context, method string, p any) (ScriptResult, error) {
	var r ScriptResult
	err := c.Call(ctx, method, p, &r)
	if err == nil && r.Type == "exception" {
		if r.Exception == nil {
			return r, errors.New("missing exception details")
		}
		return r, r.Exception
	}
	return r, err
}
func (c *Client) Evaluate(ctx context.Context, p Evaluation) (ScriptResult, error) {
	return c.script(ctx, "script.evaluate", p)
}
func (c *Client) CallFunction(ctx context.Context, p Function) (ScriptResult, error) {
	return c.script(ctx, "script.callFunction", p)
}
func (c *Client) AddPreloadScript(ctx context.Context, p Preload) (string, error) {
	var r struct {
		Value string `json:"script"`
	}
	err := c.Call(ctx, "script.addPreloadScript", p, &r)
	return r.Value, err
}
func (c *Client) RemovePreloadScript(ctx context.Context, script string) error {
	return c.Call(ctx, "script.removePreloadScript", struct {
		Value string `json:"script"`
	}{script}, nil)
}
func (c *Client) Disown(ctx context.Context, target Target, handles []string) error {
	return c.Call(ctx, "script.disown", struct {
		Target  Target   `json:"target"`
		Handles []string `json:"handles"`
	}{target, handles}, nil)
}

type Pair struct{ Key, Value any }

func decode[T any](data json.RawMessage) (T, error) {
	var value T
	err := json.Unmarshal(data, &value)
	return value, err
}

// GoValue converts serialized values and preserves references to opaque objects.
func (v RemoteValue) GoValue() (any, error) {
	if len(v.Value) == 0 && (v.Handle != "" || v.InternalID != "") {
		return v, nil
	}
	switch v.Type {
	case "undefined", "null":
		return nil, nil
	case "string", "date":
		return decode[string](v.Value)
	case "boolean":
		return decode[bool](v.Value)
	case "number":
		switch string(v.Value) {
		case `"NaN"`:
			return math.NaN(), nil
		case `"Infinity"`:
			return math.Inf(1), nil
		case `"-Infinity"`:
			return math.Inf(-1), nil
		case `"-0"`:
			return math.Copysign(0, -1), nil
		}
		return decode[float64](v.Value)
	case "bigint":
		s, err := decode[string](v.Value)
		if err != nil {
			return nil, err
		}
		n, ok := new(big.Int).SetString(s, 10)
		if !ok {
			return nil, errors.New("invalid bigint")
		}
		return n, nil
	case "array", "set", "htmlcollection", "nodelist":
		items, err := decode[[]RemoteValue](v.Value)
		if err != nil {
			return nil, err
		}
		values := make([]any, len(items))
		for i, item := range items {
			values[i], err = item.GoValue()
			if err != nil {
				return nil, err
			}
		}
		return values, nil
	case "map", "object":
		entries, err := decode[[][]json.RawMessage](v.Value)
		if err != nil {
			return nil, err
		}
		pairs := make([]Pair, 0, len(entries))
		object := make(map[string]any)
		for _, entry := range entries {
			if len(entry) != 2 {
				return nil, errors.New("invalid remote entry")
			}
			var key any
			if err := json.Unmarshal(entry[0], &key); err != nil {
				return nil, err
			}
			if _, ok := key.(string); !ok {
				k, err := decode[RemoteValue](entry[0])
				if err != nil {
					return nil, err
				}
				key, err = k.GoValue()
				if err != nil {
					return nil, err
				}
			}
			value, err := decode[RemoteValue](entry[1])
			if err != nil {
				return nil, err
			}
			item, err := value.GoValue()
			if err != nil {
				return nil, err
			}
			if v.Type == "object" {
				name, ok := key.(string)
				if !ok {
					return nil, fmt.Errorf("invalid object key %T", key)
				}
				object[name] = item
			} else {
				pairs = append(pairs, Pair{key, item})
			}
		}
		if v.Type == "object" {
			return object, nil
		}
		return pairs, nil
	default:
		return v, nil
	}
}
