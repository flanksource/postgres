package helm

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

func TestHelm(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "PostgreSQL Helm chart")
}

func run(name string, args ...string) string {
	GinkgoHelper()
	cmd := exec.Command(name, args...)
	cmd.Stderr = GinkgoWriter
	out, err := cmd.Output()
	Expect(err).NotTo(HaveOccurred(), "%s %s\n%s", name, strings.Join(args, " "), out)
	return strings.TrimSpace(string(out))
}

var _ = BeforeSuite(func() {
	if os.Getenv("USE_EXISTING_CLUSTER") == "true" {
		return
	}
	cluster := fmt.Sprintf("postgres-test-%d", time.Now().UnixNano())
	config, err := filepath.Abs("../../.tmp/" + cluster + ".kubeconfig")
	Expect(err).NotTo(HaveOccurred())
	Expect(os.MkdirAll(filepath.Dir(config), 0755)).To(Succeed())
	GinkgoT().Setenv("KUBECONFIG", config)
	run("kind", "create", "cluster", "--name", cluster, "--wait", "120s")
	if os.Getenv("SKIP_CLEANUP") != "true" {
		DeferCleanup(func() { run("kind", "delete", "cluster", "--name", cluster) })
	}
	const image = "ghcr.io/flanksource/postgres:19"
	run("docker", "tag", "flanksource/postgres:latest", image)
	run("kind", "load", "docker-image", image, "--name", cluster)
})
