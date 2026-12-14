package compose

import (
	"reflect"
	"strings"
	"testing"
)

func TestParseComposeProfiles(t *testing.T) {
	yml := `
services:
  trainer:
    image: pytorch/pytorch
    profiles: ["train", "gpu"]
  api:
    image: nginx
    profiles:
      - infer
  redis:
    image: redis:7
`
	got := ParseComposeProfiles(yml)
	want := []string{"gpu", "infer", "train"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got=%v, want=%v", got, want)
	}
}

func TestActiveProfilesFromEnvAndApply(t *testing.T) {
	baseEnv := "# secret config\nAPI_KEY=super-secret\n"
	updated, err := ApplyProfilesToEnv(baseEnv, []string{"train", "gpu", "train"})
	if err != nil {
		t.Fatalf("ApplyProfilesToEnv failed: %v", err)
	}
	if !strings.Contains(updated, "API_KEY=super-secret") {
		t.Fatalf("existing env lost: %q", updated)
	}
	got := ActiveProfilesFromEnv(updated)
	want := []string{"gpu", "train"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("ActiveProfilesFromEnv=%v, want=%v", got, want)
	}

	cleared, err := ApplyProfilesToEnv(updated, []string{})
	if err != nil {
		t.Fatalf("clear profiles failed: %v", err)
	}
	if got := ActiveProfilesFromEnv(cleared); len(got) != 0 {
		t.Fatalf("expected cleared profiles, got %v", got)
	}
	if !strings.Contains(cleared, "API_KEY=super-secret") {
		t.Fatalf("existing env lost after clear: %q", cleared)
	}
}

func TestValidateProfileNameRejectsInvalid(t *testing.T) {
	if _, err := NormalizeProfiles([]string{"-bad"}); err == nil {
		t.Fatal("expected error for leading dash")
	}
	if _, err := NormalizeProfiles([]string{"bad space"}); err == nil {
		t.Fatal("expected error for whitespace")
	}
}
