package database

import "testing"

func TestReplicaSelection(t *testing.T) {
	a, b := &Database{}, &Database{}
	pool := readPool{readers: []*Database{a, b}}
	if pool.pick() != nil {
		t.Fatal("无健康从库时应回主库")
	}
	a.healthy.Store(true)
	if pool.pick() != a || pool.pick() != a {
		t.Fatal("未跳过离线从库")
	}
	b.healthy.Store(true)
	if pool.pick() == pool.pick() {
		t.Fatal("恢复后没有轮询")
	}
}
