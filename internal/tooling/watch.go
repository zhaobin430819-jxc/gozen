package tooling

import (
	"crypto/sha256"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

type sources struct {
	dir, name, config string
}

// 按路径和内容取指纹，兼容编辑器的临时文件替换和时间戳未变的写入。
func (s sources) snapshot() ([sha256.Size]byte, error) {
	var result [sha256.Size]byte
	hash := sha256.New()
	add := func(path string) error {
		info, err := os.Lstat(path)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		// 只读取文件链接，不递归进入目录链接。链接改指、断开和恢复也会改变指纹。
		if info.Mode()&fs.ModeSymlink != 0 {
			target, err := os.Readlink(path)
			if err != nil {
				return err
			}
			hash.Write([]byte(path + "\x00" + target + "\x00"))
			info, err = os.Stat(path)
			if errors.Is(err, os.ErrNotExist) || errors.Is(err, syscall.ELOOP) || errors.Is(err, syscall.ENOTDIR) {
				return nil
			}
			if err != nil {
				return err
			}
			if !info.Mode().IsRegular() {
				return nil
			}
		}
		if !info.Mode().IsRegular() {
			return &os.PathError{Op: "监听", Path: path, Err: fs.ErrInvalid}
		}
		data, err := os.ReadFile(path)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		sum := sha256.Sum256(data)
		hash.Write([]byte(path))
		hash.Write([]byte{0})
		hash.Write(sum[:])
		return nil
	}
	for _, path := range []string{"go.mod", "go.sum", s.config} {
		if err := add(resolve(s.dir, path)); err != nil {
			return result, err
		}
	}
	for _, root := range []string{filepath.Join("cmd", s.name), "internal", "configs/shared"} {
		err := filepath.WalkDir(filepath.Join(s.dir, root), func(path string, entry fs.DirEntry, err error) error {
			if errors.Is(err, os.ErrNotExist) {
				return nil
			}
			if err != nil {
				return err
			}
			name := entry.Name()
			if strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_") || name == "vendor" {
				if entry.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			if !entry.Type().IsRegular() && entry.Type()&fs.ModeSymlink == 0 {
				return nil
			}
			if root == "configs/shared" {
				if strings.HasSuffix(name, ".yaml") || strings.HasSuffix(name, ".yml") {
					return add(path)
				}
			} else if strings.HasSuffix(name, ".go") && !strings.HasSuffix(name, "_test.go") {
				return add(path)
			}
			return nil
		})
		if err != nil {
			return result, err
		}
	}
	hash.Sum(result[:0])
	return result, nil
}
