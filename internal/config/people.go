package config

import (
	"fmt"
	"strings"

	"go.yaml.in/yaml/v3"
)

// Person is an entry of the people setting: a handle, and the name the page
// shows for it, "" when it has none. A name is only shown, never saved in a
// ticket, whose owner stays the handle.
type Person struct {
	Handle string `json:"handle"`
	Name   string `json:"name,omitempty"`
}

// UnmarshalYAML reads an entry of people from the settings file: a handle, as
// in "- bo", or a handle with its name, as in "- alice: Alice Smith".
func (p *Person) UnmarshalYAML(n *yaml.Node) error {
	switch {
	case n.Kind == yaml.ScalarNode:
		if n.Tag != "!!null" {
			p.Handle = n.Value
		}
		return nil
	case n.Kind == yaml.MappingNode && len(n.Content) == 2 &&
		n.Content[0].Kind == yaml.ScalarNode && n.Content[1].Kind == yaml.ScalarNode:
		key, val := n.Content[0], n.Content[1]
		if key.Tag != "!!null" {
			p.Handle = key.Value
		}
		if val.Tag != "!!null" {
			p.Name = strings.TrimSpace(val.Value)
		}
		if p.Name == "" {
			return fmt.Errorf("people, line %d: %q has an empty name", n.Line, p.Handle)
		}
		return nil
	}
	return fmt.Errorf("people, line %d: want a handle, or a handle with its name, such as \"alice: Alice Smith\"", n.Line)
}

// Handles are the people setting's handles, in its order.
func (c *Config) Handles() []string {
	if c.People == nil {
		return nil
	}
	out := make([]string, len(c.People))
	for i, p := range c.People {
		out[i] = p.Handle
	}
	return out
}

// Names are the names the people setting gives, by handle. It's nil when it
// gives none.
func (c *Config) Names() map[string]string {
	var out map[string]string
	for _, p := range c.People {
		if p.Name != "" {
			if out == nil {
				out = map[string]string{}
			}
			out[p.Handle] = p.Name
		}
	}
	return out
}
