package drafts

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
)

// Vim returns a real system editor, never a shell command or a key emulation.
func Vim() ([]string, error) {
	names := []string{"vim", "nvim"}
	if runtime.GOOS == "windows" {
		for _, key := range []string{"ProgramFiles", "ProgramW6432"} {
			if root := os.Getenv(key); filepath.IsAbs(root) {
				names = append(names, filepath.Join(root, "Git", "usr", "bin", "vim.exe"))
			}
		}
	}
	for _, name := range names {
		bin, err := exec.LookPath(name)
		if err != nil {
			continue
		}
		return []string{bin, "-i", "NONE", "--cmd", "set nomodeline noexrc directory=. nobackup nowritebackup noundofile nofixendofline encoding=utf-8 shortmess+=FI", "-c", "setlocal number wrap linebreak"}, nil
	}
	return nil, errors.New("install Vim, Neovim or Git for Windows")
}
