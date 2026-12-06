package wire

import (
	"bytes"
	"encoding/json"
	"fmt"
)

type Node struct {
	value any
}

func Parse(data []byte) (Node, error) {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()

	var value any

	err := decoder.Decode(&value)
	if err != nil {
		return Node{value: nil}, fmt.Errorf("parse JSON: %w", err)
	}

	return Node{value: value}, nil
}

func (n Node) Key(name string) Node {
	object, ok := n.value.(map[string]any)
	if !ok {
		return Node{value: nil}
	}

	return Node{value: object[name]}
}

func (n Node) Path(names ...string) Node {
	current := n
	for _, name := range names {
		current = current.Key(name)
	}

	return current
}

func (n Node) Exists() bool {
	return n.value != nil
}

func (n Node) Text() string {
	text, _ := n.value.(string)

	return text
}

func (n Node) Int() int64 {
	number, ok := n.value.(json.Number)
	if !ok {
		return 0
	}

	integer, err := number.Int64()
	if err != nil {
		return 0
	}

	return integer
}

func (n Node) Bool() bool {
	flag, _ := n.value.(bool)

	return flag
}

func (n Node) List() []Node {
	items, _ := n.value.([]any)
	nodes := make([]Node, 0, len(items))

	for _, item := range items {
		nodes = append(nodes, Node{value: item})
	}

	return nodes
}

func (n Node) Raw() any {
	return n.value
}
