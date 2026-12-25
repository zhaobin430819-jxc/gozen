package pagination

import (
	"encoding/json"
	"testing"
)

func TestPage(t *testing.T) {
	b, err := json.Marshal(New[int](Query{}, nil, 0))
	if err != nil || string(b) != `{"list":[],"total":0,"page":1,"page_size":20}` {
		t.Fatal(string(b), err)
	}
	if (Query{Page: 3, PageSize: 101}).Offset() != 200 {
		t.Fatal("分页偏移错误")
	}
}
