package wire_test

import (
	"testing"

	"github.com/overpas/tgc/internal/wire"
)

func TestNodeReadsNestedValues(t *testing.T) {
	t.Parallel()

	node, err := wire.Parse([]byte(`{"a":{"b":[{"c":"x"},{"c":"y"}],"n":-1001234567890,"f":true}}`))
	if err != nil {
		t.Fatal(err)
	}

	items := node.Path("a", "b").List()

	if len(items) != 2 || items[1].Key("c").Text() != "y" {
		t.Fatalf("list = %v", items)
	}

	if got := node.Path("a", "n").Int(); got != -1001234567890 {
		t.Fatalf("Int() = %d", got)
	}

	if !node.Path("a", "f").Bool() || node.Path("a", "missing", "deeper").Exists() {
		t.Fatal("Bool or Exists is wrong")
	}
}
