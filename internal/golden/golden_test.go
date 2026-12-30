package golden

import (
	"net/url"
	"testing"
	"testing/fstest"
)

func TestRead(t *testing.T) {
	recordings, err := Read(fstest.MapFS{
		"index.json": {Data: []byte(`{"states":[
			{"name":"a part","params":{"id":"7","shelf":"a b"},"operations":[
				{"operationId":"getPart","method":"GET","path":"/parts/{shelf}/{id}","query":{"shelf":"{shelf}","n":["1","2"]},"status":200,"file":"one.json"},
				{"operationId":"getPart","method":"GET","path":"/parts/{shelf}/{id}","status":404,"file":"none.json"},
				{"operationId":"setPart","method":"PUT","path":"/parts/{shelf}/{id}","headers":{"If-Match":"{id}"},"body":{"names":["x {shelf}"]},"status":204},
				{"operationId":"dropPart","method":"DELETE","path":"/parts/{id}?from={shelf}","status":200,"file":"none.json"}]},
			{"name":"no part","operations":[{"operationId":"getPart","method":"GET","path":"/parts/{shelf}/{id}","status":200,"file":"none.json"}]}]}`)},
		"one.json": {Data: []byte(`{"id":7}`)}, "none.json": {Data: []byte(`{}`)},
	})
	if err != nil || len(recordings) != 5 {
		t.Fatal(recordings, err)
	}
	one, set := recordings[0], recordings[2]
	if one.Path != "/parts/a%20b/7" || one.Query.Encode() != "n=1&n=2&shelf=a+b" || string(one.Answer) != `{"id":7}` {
		t.Error(one)
	}
	if set.Headers["if-match"] != "7" || set.Body.(map[string]any)["names"].([]any)[0] != "x a b" || set.Answer != nil {
		t.Error(set)
	}
	if drop := recordings[3]; drop.Template != "/parts/{id}" || drop.Path != "/parts/7" || drop.Query.Get("from") != "a b" {
		t.Error(drop)
	}
	for _, c := range []struct {
		path, state string
		want        *Recording
	}{
		{"/parts/a%20b/7", "", one},
		{"/parts/x/8", "a part", one},
		{"/parts/x/8", "no part", recordings[4]},
		{"/parts/x", "", nil},
	} {
		if got := Find(recordings, "GET", c.path, c.state, url.Values{}); got != c.want {
			t.Error(c.path, c.state, got)
		}
	}
	for _, index := range []string{`{`, `{"states":[{"operations":[{"file":"missing.json"}]}]}`} {
		if _, err := Read(fstest.MapFS{"index.json": {Data: []byte(index)}}); err == nil {
			t.Error("no error for", index)
		}
	}
}

func TestFits(t *testing.T) {
	if !Fits("/a/{x}/b", "/a/1/b") || Fits("/a/{x}/b", "/a/1/c") || Fits("/a/{x}", "/a/1/c") {
		t.Error("a path fits a wrong template")
	}
}
