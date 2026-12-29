package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"gozen.com/framework/internal/worker"
)

func TestWorkerBanner(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("WORKER_BANNER_ENABLED", "")
	if err := os.WriteFile("banner.txt", []byte("{service} / {env}"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("worker.yaml", []byte("namespace: demo\nbanner: {enabled: true}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	// 预先取消上下文，避免实际连接 Redis 或执行任务。
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	for _, action := range []string{"serve", "cron"} {
		var out bytes.Buffer
		cmd := command()
		cmd.SetOut(&out)
		cmd.SetArgs([]string{action, "--config", "worker.yaml", "--env", "test"})
		if err := cmd.ExecuteContext(ctx); !errors.Is(err, context.Canceled) {
			t.Fatalf("%s 未按预期取消：%v", action, err)
		}
		if got := out.String(); got != "worker "+action+" / test\n" {
			t.Fatalf("%s 横幅不匹配：%q", action, got)
		}
	}
}

func TestWorkerEnqueueLostReply(t *testing.T) {
	var accepted worker.Task
	send := func(_ context.Context, task worker.Task) (bool, error) {
		if accepted.ID == "" {
			// 模拟服务端已完成投递，但客户端没有收到回执。
			accepted = task
			return false, io.ErrUnexpectedEOF
		}
		if accepted.ID != task.ID || accepted.Kind != task.Kind || !bytes.Equal(accepted.Payload, task.Payload) {
			t.Fatal("重投改变了任务标识或参数")
		}
		return false, nil
	}
	var buf bytes.Buffer
	out := json.NewEncoder(&buf)
	task := worker.Task{Kind: "hello", Payload: json.RawMessage(`{"name":"Ada"}`)}
	err := enqueueTask(t.Context(), send, out, task)
	if !errors.Is(err, io.ErrUnexpectedEOF) || buf.Len() != 0 || strings.Contains(err.Error(), "Ada") {
		t.Fatal(err, buf.String())
	}
	_, tail, ok := strings.Cut(err.Error(), "--id ")
	id, _, _ := strings.Cut(tail, ":")
	if !ok || uuid.Validate(id) != nil || id != accepted.ID {
		t.Fatal("错误信息缺少原始任务 ID", err)
	}
	task.ID = id
	if err := enqueueTask(t.Context(), send, out, task); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), `"created":false`) || !strings.Contains(buf.String(), id) {
		t.Fatal(buf.String())
	}
}
