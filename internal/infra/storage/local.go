// storage 包提供私有的小文件存储，业务层负责鉴权和对象归属。
package storage

import (
	"context"
	"crypto/rand"
	"errors"
	"io"
	"io/fs"
	"os"
	"regexp"
	"slices"
)

var (
	ErrInvalidKey = errors.New("invalid storage key")
	ErrTooLarge   = errors.New("storage object too large")
	validDir      = regexp.MustCompile(`^[a-z0-9_-]+$`)
	validKey      = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,127}$`)
)

type Local struct {
	root     *os.Root
	maxBytes int64
}

// Open 在可信目录中为每个环境、每个端建立独立的对象目录。
func Open(dir, env, name string, maxBytes int64) (*Local, error) {
	if !validDir.MatchString(env) || !validDir.MatchString(name) || maxBytes < 1 || maxBytes > 1<<30 {
		return nil, errors.New("invalid storage scope or object size limit")
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	base, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer base.Close()
	environment, err := subdir(base, env)
	if err != nil {
		return nil, err
	}
	defer environment.Close()
	root, err := subdir(environment, name)
	if err != nil {
		return nil, err
	}
	return &Local{root: root, maxBytes: maxBytes}, nil
}

// 逐级固定目录句柄，拒绝指向同一根目录下其他端或环境的链接。
func subdir(parent *os.Root, name string) (*os.Root, error) {
	if err := parent.Mkdir(name, 0700); err != nil {
		if !errors.Is(err, os.ErrExist) {
			return nil, err
		}
		// 大小写不敏感的文件系统会让 Lstat 接受旧目录的别名，需核对磁盘上的原名。
		entries, err := fs.ReadDir(parent.FS(), ".")
		if err != nil {
			return nil, err
		}
		if !slices.ContainsFunc(entries, func(e fs.DirEntry) bool { return e.Name() == name }) {
			return nil, errors.New("storage directory name does not match configured case")
		}
	}
	info, err := parent.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, errors.New("storage subdirectory must be a directory")
	}
	root, err := parent.OpenRoot(name)
	if err != nil {
		return nil, err
	}
	current, err := root.Stat(".")
	if err != nil || !os.SameFile(info, current) {
		root.Close()
		return nil, errors.New("storage directory changed while opening")
	}
	return root, nil
}

func (l *Local) Close() error { return l.root.Close() }

// Put 先完成临时文件写入再原子替换，写入失败时保留旧对象。
func (l *Local) Put(ctx context.Context, key string, data []byte) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if !validKey.MatchString(key) {
		return ErrInvalidKey
	}
	if int64(len(data)) > l.maxBytes {
		return ErrTooLarge
	}
	tmp := ".tmp-" + rand.Text()
	f, err := l.root.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if err = errors.Join(err, f.Close(), ctx.Err()); err == nil {
		err = l.root.Rename(tmp, key)
	}
	if err != nil {
		return errors.Join(err, l.root.Remove(tmp))
	}
	return nil
}

func (l *Local) check(ctx context.Context, key string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if !validKey.MatchString(key) {
		return ErrInvalidKey
	}
	info, err := l.root.Lstat(key)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return ErrInvalidKey
	}
	return nil
}

func (l *Local) Get(ctx context.Context, key string) ([]byte, error) {
	if err := l.check(ctx, key); err != nil {
		return nil, err
	}
	f, err := l.root.Open(key)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, l.maxBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > l.maxBytes {
		return nil, ErrTooLarge
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	return data, nil
}

func (l *Local) Delete(ctx context.Context, key string) error {
	err := l.check(ctx, key)
	if err == nil {
		err = l.root.Remove(key)
	}
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}
