package tooling

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

type BuildOptions struct {
	Targets                       []string
	Out, Version, Commit, BuiltAt string
}

func Targets() []string {
	return []string{"linux/amd64", "linux/arm64", "darwin/amd64", "darwin/arm64"}
}

var buildLabel = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._+-]*$`)

func (o *BuildOptions) validate() error {
	if !buildLabel.MatchString(o.Version) || !buildLabel.MatchString(o.Commit) {
		return fmt.Errorf("版本号或提交标识无效")
	}
	if o.BuiltAt == "" {
		o.BuiltAt = time.Now().UTC().Format(time.RFC3339)
	} else if _, err := time.Parse(time.RFC3339, o.BuiltAt); err != nil {
		return fmt.Errorf("构建时间无效: %w", err)
	}
	if len(o.Targets) == 0 {
		return fmt.Errorf("至少选择一个目标平台")
	}
	for i, target := range o.Targets {
		if !slices.Contains(Targets(), target) || slices.Contains(o.Targets[:i], target) {
			return fmt.Errorf("目标平台不支持或重复: %s", target)
		}
	}
	if o.Out == "" {
		o.Out = filepath.Join("bin", "dist", o.Version)
	}
	return nil
}

// Build 在同一文件系统内暂存，全部平台通过校验后才发布整个目录。
func Build(ctx context.Context, dir string, requested []string, opts BuildOptions, stdout, stderr io.Writer) error {
	if err := opts.validate(); err != nil {
		return err
	}
	module, names, err := project(dir, requested)
	if err != nil {
		return err
	}
	dest, err := filepath.Abs(resolve(dir, opts.Out))
	if err != nil {
		return err
	}
	if _, err := os.Lstat(dest); err == nil {
		return fmt.Errorf("输出目录已存在，请用 --out 指定新目录: %s", dest)
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	parent := filepath.Dir(dest)
	if err := os.MkdirAll(parent, 0755); err != nil {
		return err
	}
	stage, err := os.MkdirTemp(parent, ".gozen-build-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	info := module + "/internal/pkg/buildinfo"
	flags := fmt.Sprintf("-X %s.Version=%s -X %s.Commit=%s -X %s.BuiltAt=%s", info, opts.Version, info, opts.Commit, info, opts.BuiltAt)
	for _, target := range opts.Targets {
		system, arch, _ := strings.Cut(target, "/")
		folder := filepath.Join(stage, system+"-"+arch)
		if err := os.Mkdir(folder, 0755); err != nil {
			return err
		}
		fmt.Fprintf(stdout, "构建 %s  %s\n", target, strings.Join(names, " "))
		args := []string{"build", "-trimpath", "-buildvcs=false", "-ldflags", flags, "-o", folder + string(os.PathSeparator)}
		for _, name := range names {
			args = append(args, "./cmd/"+name)
		}
		env := []string{"GOOS=" + system, "GOARCH=" + arch, "CGO_ENABLED=0", "GOWORK=off", "GOAMD64=v1", "GOARM64=v8.0"}
		if err := run(ctx, dir, stdout, stderr, env, "go", args...); err != nil {
			return fmt.Errorf("%s 构建失败: %w", target, err)
		}
	}
	sums, count, err := checksums(stage)
	if err != nil {
		return err
	}
	if count != len(opts.Targets)*len(names) {
		return fmt.Errorf("构建产物数量不符，实际 %d", count)
	}
	if err := os.WriteFile(filepath.Join(stage, sumFile), sums, 0644); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := os.Rename(stage, dest); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "构建完成，共 %d 个产物，校验文件 %s\n", count, filepath.Join(dest, sumFile))
	return nil
}
