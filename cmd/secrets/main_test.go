package main

import (
	"strings"
	"testing"
)

func TestPush(t *testing.T) {
	t.Setenv("GOOD", "value")
	t.Setenv("EMPTY", "")
	values := map[string]string{"OLD": "o"}
	if err := push(values, []string{"GOOD"}); err != nil || values["GOOD"] != "value" || values["OLD"] != "o" {
		t.Errorf("push() = %v, %v", values, err)
	}
	for _, names := range [][]string{nil, {"EMPTY"}, {"GOOD=hunter2"}, {"hunter2"}} {
		if err := push(values, names); err == nil || strings.Contains(err.Error(), "hunter2") {
			t.Errorf("push(%q) = %v", names, err)
		}
	}
	if len(values) != 2 {
		t.Errorf("values = %v", values)
	}
}
