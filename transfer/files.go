// Package transfer provides local file and selection rules for X_WORK attachments.
package transfer

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Bound the memory held by an in-flight batch, including CLI adapters that
// need a byte slice to build a MIME message or snapshot the file for upload.
const Limit = 100 << 20

type File struct {
	Name string `json:"name"`
	Data []byte `json:"-"`
}

func Clean(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return -1
		}
		return r
	}, strings.ToValidUTF8(s, "_"))
}

// Name treats both separators as untrusted, even on Unix. Disallow device
// names and alternate data streams on Windows. Reserve space for a suffix.
func Name(s string) string {
	s = Clean(s)
	s = strings.ReplaceAll(s, `\`, "/")
	s = s[strings.LastIndexByte(s, '/')+1:]
	s = strings.Map(func(c rune) rune {
		if strings.ContainsRune(`<>:"|?*`, c) {
			return '_'
		}
		return c
	}, s)
	s = strings.Trim(s, " .")
	if s == "" {
		return "attachment.bin"
	}
	if !filepath.IsLocal(s) {
		s = "_" + s
	}
	if len(s) > 200 {
		ext := filepath.Ext(s)
		if len(ext) > 30 {
			ext = ""
		}
		base := s[:200-len(ext)]
		for !utf8.ValidString(base) {
			base = base[:len(base)-1]
		}
		s = strings.TrimRight(base, " .") + ext
	}
	return s
}

func unique(name string, i int) string {
	if i == 0 {
		return name
	}
	ext := filepath.Ext(name)
	return fmt.Sprintf("%s (%d)%s", strings.TrimSuffix(name, ext), i, ext)
}

// Read validates the entire batch before any network call. Duplicate names
// remain distinct even when the transport takes a map keyed by filename.
func Read(paths []string, perFile int64) ([]File, error) {
	if len(paths) == 0 {
		return nil, errors.New("请指定本地文件")
	}
	var files []File
	left := int64(Limit)
	used := map[string]bool{}
	for _, path := range paths {
		name := Name(filepath.Base(path))
		info, err := os.Lstat(path)
		if err != nil || !info.Mode().IsRegular() {
			return nil, fmt.Errorf("%s · 请提供可读的普通文件", name)
		}
		max := min(left, perFile)
		if info.Size() > max {
			return nil, fmt.Errorf("%s · 超出上限，单文件 %d 字节，合计 100 MiB", name, perFile)
		}
		f, err := os.Open(path)
		if err != nil {
			return nil, fmt.Errorf("无法打开 %s", name)
		}
		st, e := f.Stat()
		if e != nil || !os.SameFile(info, st) || !st.Mode().IsRegular() {
			f.Close()
			return nil, fmt.Errorf("文件已变化 %s", name)
		}
		data, err := io.ReadAll(io.LimitReader(f, max+1))
		f.Close()
		if err != nil || int64(len(data)) != info.Size() || int64(len(data)) > max {
			return nil, fmt.Errorf("文件读取不完整 %s", name)
		}
		left -= int64(len(data))
		orig := name
		for i := 1; used[strings.ToLower(name)]; i++ {
			name = unique(orig, i)
		}
		used[strings.ToLower(name)] = true
		files = append(files, File{name, data})
	}
	return files, nil
}

// Save never opens a remote filename as a path or replaces a local file.
// A failed write removes only the incomplete file created by this invocation.
func Save(dir, name string, src io.Reader) (string, int64, error) {
	if dir == "" {
		home, e := os.UserHomeDir()
		if e != nil {
			return "", 0, e
		}
		dir = filepath.Join(home, "Downloads")
	}
	dir, err := filepath.Abs(dir)
	if err != nil {
		return "", 0, err
	}
	if err = os.MkdirAll(dir, 0700); err != nil {
		return "", 0, err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return "", 0, err
	}
	defer root.Close()
	name = Name(name)
	for i := 0; i < 10000; i++ {
		candidate := unique(name, i)
		f, err := root.OpenFile(candidate, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0600)
		if errors.Is(err, os.ErrExist) {
			continue
		}
		if err != nil {
			return "", 0, err
		}
		n, err := io.Copy(f, io.LimitReader(src, Limit+1))
		if closeErr := f.Close(); err == nil {
			err = closeErr
		}
		if n > Limit {
			err = errors.New("下载超过 100 MiB")
		}
		if err != nil {
			_ = root.Remove(candidate)
			return "", 0, err
		}
		return filepath.Join(dir, candidate), n, nil
	}
	return "", 0, errors.New("同名文件过多，请指定其他目录")
}

// Select returns zero-based indices, preserving the user's order.
func Select(spec string, count int) ([]int, error) {
	if count == 0 {
		return nil, errors.New("没有可用附件")
	}
	if spec == "" && count == 1 {
		spec = "1"
	}
	if strings.EqualFold(spec, "all") {
		spec = "1-" + strconv.Itoa(count)
	}
	invalid := fmt.Errorf("请选择 1–%d 中的编号、范围或 all", count)
	seen := map[int]bool{}
	var out []int
	for _, part := range strings.Split(spec, ",") {
		a, b, ok := strings.Cut(strings.TrimSpace(part), "-")
		if !ok {
			b = a
		}
		start, e1 := strconv.Atoi(a)
		end, e2 := strconv.Atoi(b)
		if e1 != nil || e2 != nil || start < 1 || start > end || end > count {
			return nil, invalid
		}
		for j := start - 1; j < end; j++ {
			if !seen[j] {
				seen[j] = true
				out = append(out, j)
			}
		}
	}
	return out, nil
}

// Words accepts quoted Windows paths without interpreting backslashes as
// escapes. No shell expansion, command substitution or globbing occurs.
func Words(line string) ([]string, error) {
	var out []string
	var b strings.Builder
	var quote rune
	active := false
	for _, r := range line {
		switch {
		case r == '\n' || r == '\r' || r == 0:
			return nil, errors.New("请逐条输入文件命令")
		case quote != 0:
			if r == quote {
				quote = 0
			} else {
				b.WriteRune(r)
			}
		case r == '"' || r == '\'' && !active:
			quote = r
			active = true
		case unicode.IsSpace(r):
			if active {
				out = append(out, b.String())
				b.Reset()
				active = false
			}
		default:
			b.WriteRune(r)
			active = true
		}
	}
	if quote != 0 {
		return nil, errors.New("路径的引号未闭合")
	}
	if active {
		out = append(out, b.String())
	}
	return out, nil
}

// Paths completes an explicitly typed local prefix. Return arguments that can
// be fed to Words, including quotes around names that contain spaces.
func Paths(word string, dirsOnly bool) []string {
	raw := strings.TrimPrefix(word, "\"")
	if raw == "" || strings.HasPrefix(raw, "-") || strings.HasPrefix(raw, `\\`) || strings.HasPrefix(raw, "//") {
		return nil
	}
	dir, base := filepath.Split(raw)
	root := dir
	if root == "" {
		root = "."
	}
	entries, e := os.ReadDir(root)
	if e != nil {
		return nil
	}
	var out []string
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasPrefix(strings.ToLower(name), strings.ToLower(base)) || Clean(name) != name || strings.Contains(name, "\"") {
			continue
		}
		if !entry.IsDir() && (dirsOnly || !entry.Type().IsRegular()) {
			continue
		}
		item := dir + name
		if entry.IsDir() {
			item += string(filepath.Separator)
		}
		if raw != word || strings.ContainsAny(item, " \t'") {
			item = "\"" + item + "\""
		}
		out = append(out, item)
		if len(out) >= 32 {
			break
		}
	}
	return out
}
