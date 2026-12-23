package relay

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

// One operator-configured target. Neither the browser nor the model can
// override the program, broker, credentials or command-line arguments.
type target struct{ cli, brokers, group, topic, config string }

func configured() target {
	return target{os.Getenv("RELAY_KAFKA_CLI"), os.Getenv("RELAY_KAFKA_BROKERS"), os.Getenv("RELAY_KAFKA_GROUP"), os.Getenv("RELAY_KAFKA_TOPIC"), os.Getenv("RELAY_KAFKA_CONFIG")}
}
func (t target) enabled() bool {
	return filepath.IsAbs(t.cli) && filepath.IsAbs(t.config) && t.brokers != "" && t.group != "" && t.topic != ""
}

type limited struct{ buf bytes.Buffer }

func (b *limited) Write(p []byte) (int, error) {
	if len(p)+b.buf.Len() > 1<<20 {
		return 0, errors.New("Kafka 输出超过 1 MiB")
	}
	return b.buf.Write(p)
}
func (t target) read(ctx context.Context) (sample, error) {
	if !t.enabled() {
		return sample{}, errors.New("宿主未配置只读 Kafka 目标")
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, t.cli, "--bootstrap-server", t.brokers, "--command-config", t.config, "--describe", "--group", t.group)
	cmd.Dir = filepath.Dir(t.cli)
	cmd.Env = []string{}
	for _, key := range []string{"HOME", "USER", "LOGNAME", "PATH", "JAVA_HOME", "LANG", "KRB5CCNAME", "KRB5_CONFIG", "TMPDIR"} {
		if v, ok := os.LookupEnv(key); ok {
			cmd.Env = append(cmd.Env, key+"="+v)
		}
	}
	cmd.WaitDelay = time.Second
	var out limited
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		return sample{}, errors.New("Kafka 读取失败，请检查宿主配置、只读授权和连接状态")
	}
	s, err := parse(out.buf.String(), t.topic)
	if err == nil && s.group != t.group {
		return sample{}, errors.New("返回的消费组与宿主配置不一致")
	}
	return s, err
}
func (t target) collect(ctx context.Context) (Snapshot, error) {
	a, err := t.read(ctx)
	if err != nil {
		return Snapshot{}, err
	}
	start := time.Now()
	select {
	case <-time.After(10 * time.Second):
	case <-ctx.Done():
		return Snapshot{}, ctx.Err()
	}
	b, err := t.read(ctx)
	if err != nil {
		return Snapshot{}, err
	}
	return compare(a, b, time.Since(start).Seconds(), "Kafka · 只读采样")
}
