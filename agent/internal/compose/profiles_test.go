package compose

import (
	"reflect"
	"strings"
	"testing"
)

func TestInspectComposeProfiles(t *testing.T) {
	yml := `
services:
  trainer:
    image: pytorch/pytorch:latest
    profiles: ["train", "gpu"]
  infer:
    image: vllm/vllm-openai:latest
    profiles:
      - infer
`
	got := InspectComposeProfiles(yml)
	if got.ServiceCount != 2 {
		t.Fatalf("expected 2 services, got %d", got.ServiceCount)
	}
	if !got.AllServicesProfiled {
		t.Fatalf("expected AllServicesProfiled=true")
	}
	wantProfiles := []string{"gpu", "infer", "train"}
	if !reflect.DeepEqual(got.DeclaredProfiles, wantProfiles) {
		t.Fatalf("DeclaredProfiles=%v, want %v", got.DeclaredProfiles, wantProfiles)
	}
	if len(got.DefaultServices) != 0 {
		t.Fatalf("expected no default services, got %v", got.DefaultServices)
	}
}

func TestInspectComposeProfilesMixedDefault(t *testing.T) {
	yml := `
services:
  redis:
    image: redis:7
  trainer:
    image: pytorch/pytorch:latest
    profiles: ["train"]
`
	got := InspectComposeProfiles(yml)
	if got.AllServicesProfiled {
		t.Fatalf("expected AllServicesProfiled=false when default service exists")
	}
	if !reflect.DeepEqual(got.DefaultServices, []string{"redis"}) {
		t.Fatalf("DefaultServices=%v, want [redis]", got.DefaultServices)
	}
	if !reflect.DeepEqual(got.DeclaredProfiles, []string{"train"}) {
		t.Fatalf("DeclaredProfiles=%v, want [train]", got.DeclaredProfiles)
	}
}

func TestCheckUpProfiles(t *testing.T) {
	yml := `
services:
  trainer:
    image: pytorch/pytorch:latest
    profiles: ["train"]
`
	if err := CheckUpProfiles(yml, "", nil); err == nil {
		t.Fatal("expected error when no profile enabled")
	} else if !strings.Contains(err.Error(), "train") || !strings.Contains(err.Error(), "COMPOSE_PROFILES") {
		t.Fatalf("unexpected error message: %v", err)
	}

	if err := CheckUpProfiles(yml, "COMPOSE_PROFILES=train\n", nil); err != nil {
		t.Fatalf("expected nil with COMPOSE_PROFILES=train, got %v", err)
	}

	if err := CheckUpProfiles(yml, "", []string{"train"}); err != nil {
		t.Fatalf("expected nil with explicit profile train, got %v", err)
	}

	if err := CheckUpProfiles(yml, "", []string{"infer"}); err == nil {
		t.Fatal("expected error when enabled profile matches no service")
	} else if !strings.Contains(err.Error(), "infer") || !strings.Contains(err.Error(), "train") {
		t.Fatalf("unexpected mismatch error: %v", err)
	}
}

func TestComposeArgsWithOptionsProfilesBeforeSubcommand(t *testing.T) {
	got := composeArgsWithOptions("demo", "/opt/demo/compose.yml", "/opt/demo/.env", []string{"gpu", "train"}, "up", "-d")
	want := []string{
		"compose",
		"-f", "/opt/demo/compose.yml",
		"--project-name", "demo",
		"--env-file", "/opt/demo/.env",
		"--profile", "gpu",
		"--profile", "train",
		"up", "-d",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("args=%v, want %v", got, want)
	}
}

func TestNormalizeProfilesValidation(t *testing.T) {
	got, err := NormalizeProfiles([]string{" train ", "gpu", "train"})
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if !reflect.DeepEqual(got, []string{"gpu", "train"}) {
		t.Fatalf("got=%v", got)
	}
	if _, err := NormalizeProfiles([]string{"--evil"}); err == nil {
		t.Fatal("expected leading dash to be rejected")
	}
}

func TestSanitizeComposeOutputRedactsSecretsAndKeepsTail(t *testing.T) {
	yml := `
services:
  app:
    image: nginx:latest
    environment:
      API_TOKEN: inline-super-secret
`
	env := "DB_PASS=my-db-secret\n"
	output := "line1\nfailed to connect with my-db-secret and inline-super-secret\nservices.app.ports invalid"
	safe, ok := SanitizeComposeOutput(output, yml, env, nil, 2, 500)
	if !ok {
		t.Fatal("expected ok=true")
	}
	if strings.Contains(safe, "my-db-secret") || strings.Contains(safe, "inline-super-secret") {
		t.Fatalf("secret leaked in sanitized output: %q", safe)
	}
	if strings.Contains(safe, "line1") {
		t.Fatalf("expected only last 2 lines, got: %q", safe)
	}
	if !strings.Contains(safe, "services.app.ports invalid") {
		t.Fatalf("expected error detail preserved, got: %q", safe)
	}

	// fail-closed: .env 含变量插值时必须拒绝回显输出
	if _, ok := SanitizeComposeOutput(output, yml, "DB_PASS=${OTHER}\n", nil, 20, 500); ok {
		t.Fatal("expected fail-closed ok=false for interpolated .env")
	}
}
