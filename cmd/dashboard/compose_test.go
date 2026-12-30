package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestComposeDeployment(t *testing.T) {
	cli, err := exec.LookPath("docker")
	args := []string{"compose"}
	if err != nil {
		cli, err = exec.LookPath("docker-compose")
		if err != nil {
			t.Skip("Docker Compose is not installed")
		}
		args = nil
	}
	manifest, err := os.ReadFile("../../compose.yaml")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "compose.yaml"), manifest, 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ env, ip, port, origin string }{
		{"", "127.0.0.1", "8080", ""},
		{"VIEWER_BIND_ADDRESS=192.168.1.2\nVIEWER_PORT=8081\nVIEWER_PUBLIC_ORIGIN=http://192.168.1.2:8081\n", "192.168.1.2", "8081", "http://192.168.1.2:8081"},
	} {
		if err := os.WriteFile(filepath.Join(dir, ".env"), []byte(tc.env), 0600); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command(cli, append(args, "config", "--format", "json")...)
		cmd.Dir = dir
		cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + os.Getenv("HOME")}
		data, err := cmd.Output()
		if err != nil {
			t.Fatal(err)
		}
		var project struct {
			Services struct {
				Dashboard struct {
					Restart     string
					Environment map[string]string
					Ports       []struct {
						Host      string `json:"host_ip"`
						Published string
						Target    int
					}
					Volumes     []struct{ Source, Target string }
					Healthcheck struct{ Test []string }
				}
			}
		}
		if err := json.Unmarshal(data, &project); err != nil {
			t.Fatal(err)
		}
		d := project.Services.Dashboard
		if len(d.Ports) != 1 || d.Ports[0].Host != tc.ip || d.Ports[0].Published != tc.port || d.Ports[0].Target != 8080 ||
			d.Environment["VIEWER_PUBLIC_ORIGIN"] != tc.origin || d.Environment["LISTEN_ADDR"] != ":8080" || d.Environment["DATABASE_PATH"] != "/data/dashboard.db" ||
			len(d.Volumes) != 1 || d.Volumes[0].Source != "dashboard-data" || d.Volumes[0].Target != "/data" ||
			d.Restart != "unless-stopped" || len(d.Healthcheck.Test) == 0 {
			t.Fatalf("unexpected Compose configuration: %s", data)
		}
	}
}
