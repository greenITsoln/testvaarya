//go:build docker

package deploy_test

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDockerImageBuildAndProbes(t *testing.T) {
	if _, err := exec.LookPath("docker"); err != nil {
		t.Skip("docker not available")
	}
	apiDir, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	tag := fmt.Sprintf("varyaa-api-smoke:%d", time.Now().UnixNano())
	run := func(name string, args ...string) {
		t.Helper()
		cmd := exec.Command(name, args...)
		cmd.Dir = apiDir
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%s %v: %v\n%s", name, args, err, out)
		}
	}
	defer func() { _ = exec.Command("docker", "rmi", "-f", tag).Run() }()
	run("docker", "build", "-t", tag, apiDir)

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	port := "19117"
	dbURL := os.Getenv("TEST_DATABASE_URL")
	if dbURL == "" {
		dbURL = "postgresql://varyaa:varyaa_local@host.docker.internal:5433/varyaa_test"
	}
	hostPort := "127.0.0.1:" + port
	args := []string{
		"run", "-d", "--rm",
		"-p", hostPort + ":8080",
		"-e", "APP_ENV=test",
		"-e", "PORT=8080",
		"-e", "DATABASE_URL=" + dbURL,
		"-e", "WEB_ORIGIN=http://127.0.0.1:5199",
		"-e", "SESSION_SECRET=local-docker-smoke-session-secret-32ch",
		"-e", "OTP_PEPPER=local-docker-smoke-otp-pepper-32chars",
		"-e", "TOTP_ENCRYPTION_KEY=AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=",
		"-e", "EMAIL_PROVIDER=memory",
		"-e", "PAYMENT_PROVIDER=simulator",
		"-e", "PAYMENT_MODE=local",
		"-e", "FILE_ROOT=/tmp/files",
		"--entrypoint", "/bin/sh",
		tag,
		"-c", "/app/varyaa migrate && exec /app/varyaa",
	}
	idBytes, err := exec.CommandContext(ctx, "docker", args...).CombinedOutput()
	if err != nil {
		t.Fatalf("docker run: %v\n%s", err, idBytes)
	}
	container := strings.TrimSpace(string(idBytes))
	defer func() { _ = exec.Command("docker", "stop", container).Run() }()

	base := "http://" + hostPort
	deadline := time.Now().Add(90 * time.Second)
	for {
		res, err := http.Get(base + "/livez")
		if err == nil && res.StatusCode == http.StatusOK {
			body, _ := io.ReadAll(res.Body)
			res.Body.Close()
			if string(body) == "ok" {
				break
			}
		}
		if time.Now().After(deadline) {
			logs, _ := exec.Command("docker", "logs", container).CombinedOutput()
			state, _ := exec.Command("docker", "inspect", "-f", "{{.State.Status}}", container).CombinedOutput()
			t.Fatalf("livez timeout status=%s\n%s", strings.TrimSpace(string(state)), logs)
		}
		running, _ := exec.Command("docker", "inspect", "-f", "{{.State.Running}}", container).CombinedOutput()
		if strings.TrimSpace(string(running)) != "true" {
			logs, _ := exec.Command("docker", "logs", container).CombinedOutput()
			t.Fatalf("container exited before livez\n%s", logs)
		}
		time.Sleep(time.Second)
	}
	ready, err := http.Get(base + "/readyz")
	if err != nil {
		t.Fatal(err)
	}
	defer ready.Body.Close()
	if ready.StatusCode != http.StatusOK {
		t.Fatalf("readyz %d", ready.StatusCode)
	}
}