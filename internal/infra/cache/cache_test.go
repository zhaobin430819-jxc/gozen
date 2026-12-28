package cache

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestMemory(t *testing.T) {
	c := Cache{Store: NewMemory(1), TTL: time.Minute}
	ctx := t.Context()
	var calls atomic.Int32
	var wg sync.WaitGroup
	for range 30 {
		wg.Go(func() {
			v, err := c.GetOrLoad(ctx, "k", func(context.Context) ([]byte, error) { calls.Add(1); return []byte("x"), nil })
			if err != nil || string(v) != "x" {
				t.Error(err)
				return
			}
			v[0] = 'y'
		})
	}
	wg.Wait()
	if calls.Load() != 1 {
		t.Fatal(calls.Load())
	}
	c.Set(ctx, "b", nil, time.Nanosecond)
	if _, err := c.Get(ctx, "k"); !errors.Is(err, ErrMiss) {
		t.Fatal("未淘汰")
	}
	if _, err := c.Get(ctx, "b"); !errors.Is(err, ErrMiss) {
		t.Fatal("未过期")
	}
	if _, err := c.GetOrLoad(ctx, "panic", func(context.Context) ([]byte, error) { panic("bad") }); err == nil {
		t.Fatal("回源错误未处理")
	}
}

type remote struct{ *Memory }

func (r remote) ReadTTL(ctx context.Context, key string) ([]byte, time.Duration, error) {
	v, err := r.Get(ctx, key)
	return v, time.Minute, err
}

func TestMulti(t *testing.T) {
	ctx := t.Context()
	m := Multi{Local: NewMemory(1), Remote: remote{NewMemory(1)}}
	m.Remote.Set(ctx, "k", []byte("remote"), time.Minute)
	if v, err := m.Get(ctx, "k"); err != nil || string(v) != "remote" {
		t.Fatal(err)
	}
	if _, err := m.Local.Get(ctx, "k"); err != nil {
		t.Fatal(err)
	}
	if err := m.Delete(ctx, "k"); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Get(ctx, "k"); !errors.Is(err, ErrMiss) {
		t.Fatal(err)
	}
}
func TestOperations(t *testing.T) {
	ctx := t.Context()
	store := NewMemory(10)
	c := &Cache{Store: store, Namespace: "demo", TTL: time.Minute, Jitter: time.Second}
	type user struct{ ID int }
	if err := Set(ctx, c, "a", user{42}, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Get(ctx, "demo:a"); err != nil {
		t.Fatal(err)
	}
	if v, err := Get[user](ctx, c, "a"); err != nil || v.ID != 42 {
		t.Fatal(v, err)
	}
	if ttl, err := c.Remaining(ctx, "a"); err != nil || ttl > time.Minute || ttl < 58*time.Second {
		t.Fatal(ttl, err)
	}
	if err := c.Set(ctx, "b", []byte("b"), 0); err != nil {
		t.Fatal(err)
	}
	v, err := c.GetMany(ctx, "a", "b", "missing")
	if err != nil || len(v) != 2 || c.Stats().HitRate() != 0.75 {
		t.Fatal(err, v, c.Stats())
	}
	if err = c.DeleteMany(ctx, "a", "b"); err != nil {
		t.Fatal(err)
	}
	if ok, err := c.Exists(ctx, "a"); ok || err != nil {
		t.Fatal(ok, err)
	}
}

type delayedRead struct {
	remote
	reading, resume chan struct{}
}

func (d delayedRead) ReadTTL(ctx context.Context, key string) ([]byte, time.Duration, error) {
	v, ttl, err := d.remote.ReadTTL(ctx, key)
	close(d.reading)
	<-d.resume
	return v, ttl, err
}

func resubscribeWhileBlocked(t *testing.T, m *Multi) {
	t.Helper()
	cleared := make(chan struct{})
	go func() { m.Subscribed(); close(cleared) }()
	select {
	case <-cleared:
	case <-time.After(time.Second):
		t.Fatal("重连被在途请求阻塞")
	}
}

func TestResubscribeDoesNotBlockOtherKeys(t *testing.T) {
	ctx := t.Context()
	store := delayedRead{remote{NewMemory(2)}, make(chan struct{}), make(chan struct{})}
	resume := sync.OnceFunc(func() { close(store.resume) })
	defer resume()
	m := Multi{Local: NewMemory(2), Remote: store}
	m.Subscribed()
	if err := store.Set(ctx, "?", []byte("before"), time.Minute); err != nil {
		t.Fatal(err)
	}
	// “?” 位于最后一个分片，“@” 位于第一个分片。
	read := make(chan error, 1)
	go func() { _, err := m.Get(ctx, "?"); read <- err }()
	<-store.reading
	resubscribeWhileBlocked(t, &m)
	if err := m.Local.Set(ctx, "@", []byte("hit"), time.Minute); err != nil {
		t.Fatal(err)
	}
	v, err := m.Get(ctx, "@")
	resume()
	if err != nil || string(v) != "hit" {
		t.Fatal("无关分片读取失败", err)
	}
	if err := <-read; err != nil {
		t.Fatal(err)
	}
	if _, err := m.Local.Get(ctx, "?"); !errors.Is(err, ErrMiss) || m.Reconnects() != 1 {
		t.Fatal("重连后仍有旧副本", err)
	}
}

func TestSlowLoaderCannotOverwriteChanges(t *testing.T) {
	for _, event := range []string{"重连", "重连后键缺失", "失效通知", "并发写", "远端写入但未通知", "删除", "删除通知", "其他键失效", "正常回填"} {
		t.Run(event, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
			defer cancel()
			store := remote{NewMemory(4)}
			m := &Multi{Local: NewMemory(4), Remote: store}
			c := &Cache{Store: m, TTL: time.Minute, Namespace: "ns"}
			m.Subscribed()
			const key = "ns:k"
			started, resume := make(chan struct{}), make(chan struct{})
			type result struct {
				value []byte
				err   error
			}
			done := make(chan result, 1)
			go func() {
				v, err := c.GetOrLoad(ctx, "k", func(ctx context.Context) ([]byte, error) {
					close(started)
					select {
					case <-resume:
						return []byte("old"), nil
					case <-ctx.Done():
						return nil, ctx.Err()
					}
				})
				done <- result{v, err}
			}()
			select {
			case <-started:
			case <-ctx.Done():
				t.Fatal("未开始回源")
			}
			want := "new"
			switch event {
			case "重连", "失效通知", "远端写入但未通知":
				if err := store.Set(ctx, key, []byte(want), time.Minute); err != nil {
					t.Fatal(err)
				}
				if event == "重连" {
					m.Subscribed()
				}
				if event == "失效通知" {
					m.Invalidate(ctx, key)
				}
			case "并发写":
				if err := c.Set(ctx, "k", []byte(want), 0); err != nil {
					t.Fatal(err)
				}
			case "删除":
				want = ""
				if err := c.Delete(ctx, "k"); err != nil {
					t.Fatal(err)
				}
			case "删除通知":
				want = ""
				m.Invalidate(ctx, key)
			case "重连后键缺失":
				want = ""
				m.Subscribed()
			case "其他键失效", "正常回填":
				want = "old"
				if event == "其他键失效" {
					m.Invalidate(ctx, "ns:other")
				}
			}
			close(resume)
			got := <-done
			check := func(v []byte, err error) {
				t.Helper()
				if want == "" && errors.Is(err, ErrMiss) {
					return
				}
				if err != nil || string(v) != want || want == "" {
					t.Fatalf("得到 %q %v，期望 %q", v, err, want)
				}
			}
			check(got.value, got.err)
			check(m.Local.Get(ctx, key))
			check(store.Get(ctx, key))
			if len(m.loads) != 0 {
				t.Fatal("回源记录未释放")
			}
		})
	}
}

type delayedWrite struct {
	remote
	written, resume chan struct{}
}

func (d delayedWrite) Set(ctx context.Context, k string, v []byte, ttl time.Duration) error {
	err := d.remote.Set(ctx, k, v, ttl)
	close(d.written)
	<-d.resume
	return err
}

func TestResubscribeDuringSet(t *testing.T) {
	ctx := t.Context()
	store := delayedWrite{remote{NewMemory(1)}, make(chan struct{}), make(chan struct{})}
	resume := sync.OnceFunc(func() { close(store.resume) })
	defer resume()
	m := Multi{Local: NewMemory(1), Remote: store}
	m.Subscribed()
	done := make(chan error, 1)
	go func() { done <- m.Set(ctx, "k", []byte("old"), time.Minute) }()
	<-store.written
	if err := store.remote.Set(ctx, "k", []byte("new"), time.Minute); err != nil {
		t.Fatal(err)
	}
	resubscribeWhileBlocked(t, &m)
	resume()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if v, err := m.Get(ctx, "k"); err != nil || string(v) != "new" {
		t.Fatal(string(v), err)
	}
}

func TestExpiredFillKeepsOtherKeys(t *testing.T) {
	ctx := t.Context()
	m := Multi{Local: NewMemory(1), Remote: remote{NewMemory(2)}}
	if err := m.Local.Set(ctx, "live", []byte("keep"), time.Minute); err != nil {
		t.Fatal(err)
	}
	if err := m.fillLocal(ctx, "other", []byte("old"), time.Now().Add(-time.Second), 0); err != nil {
		t.Fatal(err)
	}
	if v, err := m.Local.Get(ctx, "live"); err != nil || string(v) != "keep" {
		t.Fatal("已过期的回填挤出了有效副本", v, err)
	}
}

func TestSingleStoreConditionalFill(t *testing.T) {
	ctx := t.Context()
	c := Cache{Store: NewMemory(2), TTL: time.Minute}
	v, err := c.GetOrLoad(ctx, "k", func(ctx context.Context) ([]byte, error) {
		return []byte("old"), c.Set(ctx, "k", []byte("new"), 0)
	})
	if err != nil || string(v) != "new" {
		t.Fatal(string(v), err)
	}
}

// 仅实现原有 Remote 接口，模拟自定义后端在写前复查时重连。
type recheckingRemote struct {
	Remote
	onRead func()
}

func (r *recheckingRemote) ReadTTL(ctx context.Context, key string) ([]byte, time.Duration, error) {
	v, ttl, err := r.Remote.ReadTTL(ctx, key)
	if r.onRead != nil {
		r.onRead()
	}
	return v, ttl, err
}

func TestResubscribeDuringFallbackCheck(t *testing.T) {
	ctx := t.Context()
	store := &recheckingRemote{Remote: remote{NewMemory(1)}}
	m := &Multi{Local: NewMemory(1), Remote: store}
	m.Subscribed()
	c := Cache{Store: m, TTL: time.Minute}
	_, err := c.GetOrLoad(ctx, "k", func(context.Context) ([]byte, error) {
		store.onRead = sync.OnceFunc(m.Subscribed)
		return []byte("old"), nil
	})
	if !errors.Is(err, ErrMiss) {
		t.Fatal("复查期间重连应丢弃旧值", err)
	}
	if _, err := store.Get(ctx, "k"); !errors.Is(err, ErrMiss) {
		t.Fatal("复查期间重连后仍写入旧值", err)
	}
}
