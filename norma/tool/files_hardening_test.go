package tool

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestEditRejectsEmptyOldString(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "f.txt")
	for _, replaceAll := range []bool{false, true} {
		os.WriteFile(p, []byte("abc"), 0o644)
		r := run(t, NewEdit(), dir, map[string]any{"file_path": "f.txt", "old_string": "", "new_string": "X", "replace_all": replaceAll})
		if !r.IsError || !strings.Contains(r.Flatten(), "old_string must not be empty") {
			t.Fatalf("replace_all=%v: want empty-old_string error, got %q", replaceAll, r.Flatten())
		}
		if b, _ := os.ReadFile(p); string(b) != "abc" {
			t.Fatalf("replace_all=%v: file modified: %q", replaceAll, b)
		}
	}
}

func TestMultiEditRejectsEmptyOldString(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "f.txt")
	os.WriteFile(p, []byte("abc"), 0o644)
	r := run(t, NewMultiEdit(), dir, map[string]any{"file_path": "f.txt", "edits": []any{
		map[string]any{"old_string": "a", "new_string": "A"},
		map[string]any{"old_string": "", "new_string": "X", "replace_all": true},
	}})
	if !r.IsError || !strings.Contains(r.Flatten(), "edit 2: old_string must not be empty") {
		t.Fatalf("want edit-2 error, got %q", r.Flatten())
	}
	if b, _ := os.ReadFile(p); string(b) != "abc" {
		t.Fatalf("file modified: %q", b)
	}
}

func TestReadLineSemantics(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string) { os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644) }
	read := func(in map[string]any) string { return run(t, NewRead(), dir, in).Flatten() }

	write("empty.txt", "")
	if got := read(map[string]any{"file_path": "empty.txt"}); got != "(file is empty)" {
		t.Fatalf("empty: %q", got)
	}
	write("two.txt", "a\nb\n")
	if got := read(map[string]any{"file_path": "two.txt"}); got != "     1\ta\n     2\tb\n" {
		t.Fatalf("trailing newline: %q", got)
	}
	write("nonl.txt", "a\nb")
	if got := read(map[string]any{"file_path": "nonl.txt"}); got != "     1\ta\n     2\tb\n" {
		t.Fatalf("no trailing newline: %q", got)
	}
	write("five.txt", "1\n2\n3\n4\n5\n")
	if got := read(map[string]any{"file_path": "five.txt", "offset": 2, "limit": 2}); got != "     2\t2\n     3\t3\n" {
		t.Fatalf("offset/limit: %q", got)
	}
	if got := read(map[string]any{"file_path": "five.txt", "offset": 9}); got != "(no lines in the requested range)" {
		t.Fatalf("past EOF: %q", got)
	}
	write("crlf.txt", "a\r\nb\r\n")
	if got := read(map[string]any{"file_path": "crlf.txt"}); got != "     1\ta\r\n     2\tb\r\n" {
		t.Fatalf("crlf preserved: %q", got)
	}
}

func TestReadRejectsNonRegularFile(t *testing.T) {
	dir := t.TempDir()
	if err := syscall.Mkfifo(filepath.Join(dir, "pipe"), 0o644); err != nil {
		t.Skip(err)
	}
	done := make(chan Result, 1)
	go func() { done <- run(t, NewRead(), dir, map[string]any{"file_path": "pipe"}) }()
	select {
	case r := <-done:
		if !r.IsError || !strings.Contains(r.Flatten(), "not a regular file") {
			t.Fatalf("want not-regular error, got %q", r.Flatten())
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Read blocked on a FIFO")
	}
}

func TestReadStopsAtLimitWithoutLoadingFile(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "big.txt")
	f, _ := os.Create(p)
	f.WriteString("first\nsecond\n" + strings.Repeat("pad\n", 4000))
	// A sparse 1 GiB tail, past the 8 KB binary sniff: reading it whole would
	// allocate >1 GiB.
	f.Truncate(1 << 30)
	f.Close()
	out := run(t, NewRead(), dir, map[string]any{"file_path": "big.txt", "limit": 2}).Flatten()
	if out != "     1\tfirst\n     2\tsecond\n" {
		t.Fatalf("got %q", out)
	}
}

func TestReadCancelled(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "f.txt"), []byte(strings.Repeat("x\n", 10)), 0o644)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	raw, _ := json.Marshal(map[string]any{"file_path": "f.txt"})
	r, _ := NewRead().Call(ctx, raw, &ToolContext{WorkingDir: dir})
	if !r.IsError {
		t.Fatalf("cancelled Read should error, got %q", r.Flatten())
	}
}

func TestWebFetchDecodesCharset(t *testing.T) {
	gbk := string([]byte{0xB5, 0xC7, 0xC2, 0xBC, 0xCF, 0xB5, 0xCD, 0xB3}) // 登录系统
	cases := []struct {
		name, ctype, body string
	}{
		{"header charset", "text/html; charset=GBK", "<title>" + gbk + "</title>"},
		{"meta charset only", "text/html", `<meta charset="gb2312"><title>` + gbk + "</title>"},
		{"meta http-equiv", "text/html", `<meta http-equiv="Content-Type" content="text/html; charset=gbk"><title>` + gbk + "</title>"},
		{"plain text header", "text/plain; charset=gbk", gbk},
		{"utf-8 undeclared, high bytes past 1KiB", "application/json", `{"pad":"` + strings.Repeat("a", 2000) + `","t":"登录系统"}`},
		{"utf-8 body under a lying latin-1 header", "text/html; charset=iso-8859-1", "<title>登录系统</title>"},
		{"utf-8 BOM stripped", "text/plain", "\uFEFF登录系统"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", c.ctype)
				w.Write([]byte(c.body))
			}))
			defer srv.Close()
			raw, _ := json.Marshal(map[string]any{"url": srv.URL})
			r, err := NewWebFetch(WebFetchConfig{}).Call(context.Background(), raw, &ToolContext{})
			if err != nil {
				t.Fatal(err)
			}
			out := r.Flatten()
			if !strings.Contains(out, "登录系统") || strings.Contains(out, "\uFEFF") {
				t.Fatalf("not decoded: %q", out)
			}
		})
	}
}

func TestTrimPartialRune(t *testing.T) {
	full := []byte("ab登")
	for cut := len(full) - 2; cut < len(full); cut++ {
		if got := string(trimPartialRune(full[:cut])); got != "ab" {
			t.Fatalf("cut %d: %q", cut, got)
		}
	}
	if got := string(trimPartialRune(full)); got != "ab登" {
		t.Fatalf("full: %q", got)
	}
}

func TestWalksHonorCancellation(t *testing.T) {
	t.Setenv("NORMA_DISABLE_RIPGREP", "1")
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "a.go"), []byte("Foo\n"), 0o644)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	for _, c := range []struct {
		tl CoreTool
		in map[string]any
	}{
		{NewGlob(), map[string]any{"pattern": "**/*.go"}},
		{NewGrep(), map[string]any{"pattern": "Foo"}},
	} {
		raw, _ := json.Marshal(c.in)
		r, _ := c.tl.Call(ctx, raw, &ToolContext{WorkingDir: dir})
		if !r.IsError || !strings.Contains(r.Flatten(), "cancel") {
			t.Fatalf("%s: want cancellation error, got %q", c.tl.Name(), r.Flatten())
		}
	}
}
