package transfer

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

type broken struct{}

func (broken) Read([]byte) (int, error) { return 0, errors.New("broken") }
func TestSaveRead(t *testing.T) {
	d := t.TempDir()
	for _, want := range []string{"报告.pdf", "报告 (1).pdf"} {
		got, n, e := Save(d, `..\..\报告.pdf`, bytes.NewReader([]byte{0, 255, 1}))
		if e != nil || n != 3 || got != filepath.Join(d, want) {
			t.Fatal(got, n, e)
		}
	}
	if _, _, err := Save(d, "failed", broken{}); err == nil {
		t.Fatal("incomplete download")
	}
	if _, e := os.Stat(filepath.Join(d, "failed")); !os.IsNotExist(e) {
		t.Fatal("partial file")
	}
	p := filepath.Join(d, "报告.pdf")
	fs, e := Read([]string{p, p}, 3)
	if e != nil || len(fs) != 2 || fs[1].Name != "报告 (1).pdf" || !bytes.Equal(fs[1].Data, []byte{0, 255, 1}) {
		t.Fatal(fs, e)
	}
	if _, e := Read([]string{p}, 2); e == nil {
		t.Fatal("accepted too much")
	}
	if _, e := Read([]string{p, d}, 3); e == nil {
		t.Fatal("accepted directory")
	}
	for _, s := range []string{"/../../", `..\a:evil`, "\x1b[2J\u202etest", "...", "NUL.txt", strings.Repeat("中", 500) + ".csv"} {
		n := Name(s)
		if !filepath.IsLocal(n) || strings.ContainsAny(n, ":\\/\x1b\u202e") || len(n) > 200 {
			t.Fatal(n)
		}
	}
}
func TestArguments(t *testing.T) {
	d := t.TempDir()
	file := filepath.Join(d, "file with spaces.pdf")
	if err := os.WriteFile(file, []byte("one"), 0600); err != nil {
		t.Fatal(err)
	}
	matches := Paths(filepath.Join(d, "fi"), false)
	if len(matches) != 1 {
		t.Fatal(matches)
	}
	words, err := Words(matches[0])
	if err != nil || len(words) != 1 || words[0] != file {
		t.Fatal(words, err)
	}
	if len(Paths(filepath.Join(d, "fi"), true)) != 0 {
		t.Fatal("file suggested for directory")
	}
	a, e := Words(`"D:\my files\报表.xlsx" 'a b' o'neil --out="my folder"`)
	if e != nil || !slices.Equal(a, []string{`D:\my files\报表.xlsx`, "a b", "o'neil", "--out=my folder"}) {
		t.Fatal(a, e)
	}
	if _, e := Words(`"unclosed`); e == nil {
		t.Fatal("quote")
	}
	sel, e := Select("2, 1-3", 3)
	if e != nil || !slices.Equal(sel, []int{1, 0, 2}) {
		t.Fatal(sel, e)
	}
	for _, s := range []string{"0", "2-1", "1-5", "", "1,", "1-99999999999"} {
		if _, err := Select(s, 3); err == nil {
			t.Fatal(s)
		}
	}
}
