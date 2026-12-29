package codegen

import (
	"errors"
	"fmt"
	"os"
	"syscall"
)

// 锁定项目根目录本身，避免锁文件被删除或替换。关闭描述符或进程退出时自动释放。
// 从检查项目、分配端口到完成写入或回滚，所有生成命令共用这一把锁。
func OpenProject(dir string) (*os.Root, func(), error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, nil, err
	}
	lock, err := root.Open(".")
	if err != nil {
		root.Close()
		return nil, nil, err
	}
	closeProject := func() {
		lock.Close()
		root.Close()
	}
	for {
		err = syscall.Flock(int(lock.Fd()), syscall.LOCK_EX)
		if !errors.Is(err, syscall.EINTR) {
			break
		}
	}
	if err != nil {
		closeProject()
		return nil, nil, fmt.Errorf("锁定项目目录失败: %w", err)
	}
	return root, closeProject, nil
}
