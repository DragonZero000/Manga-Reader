package browser

import (
	"os/exec"
	"path/filepath"
	"testing"
)

// Юнит-тесты общего JS content-скрипта (node --test); без Node пропускаются.
func TestAvailabilityCoreJS(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node не найден")
	}
	cmd := exec.Command(node, "--test", filepath.Join("exttest", "availability-core.test.js"))
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("js tests: %v\n%s", err, out)
	}
}
