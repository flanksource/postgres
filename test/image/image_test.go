package image

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

func TestImage(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "PostgreSQL image")
}

func imageScript(args ...string) *exec.Cmd {
	cmd := exec.Command("bash", append([]string{"test/image.sh"}, args...)...)
	cmd.Dir = "../.."
	return cmd
}

var _ = Describe("PostgreSQL clusters", func() {
	cases, err := imageScript("--list").Output()
	if err != nil {
		panic(err)
	}
	for line := range strings.Lines(string(cases)) {
		fields := strings.Fields(line)
		It(fmt.Sprintf("runs %s to %s with checksums %s", fields[0], fields[1], fields[2]), func() {
			cmd := imageScript(fields...)
			cmd.Stdout, cmd.Stderr = GinkgoWriter, GinkgoWriter
			Expect(cmd.Run()).To(Succeed())
		})
	}
})

var _ = Describe("PostgreSQL environment", func() {
	It("initializes a custom database with a writable owner", func() {
		image := os.Getenv("IMAGE")
		if image == "" {
			image = "flanksource/postgres:latest"
		}
		password := fmt.Sprintf("test-%d", time.Now().UnixNano())
		out, err := exec.Command("docker", "run", "-d", "--network", "none",
			"-e", "POSTGRES_DB=mission_control", "-e", "POSTGRES_USER=testuser",
			"-e", "POSTGRES_PASSWORD="+password, image).Output()
		Expect(err).NotTo(HaveOccurred())
		id := strings.TrimSpace(string(out))
		DeferCleanup(func() {
			if CurrentSpecReport().Failed() {
				logs, err := exec.Command("docker", "logs", id).CombinedOutput()
				GinkgoWriter.Printf("%s (logs error %v)", logs, err)
			}
			Expect(exec.Command("docker", "rm", "-fv", id).Run()).To(Succeed())
		})
		Eventually(func() string {
			cmd := exec.Command("docker", "exec", id, "cat", "/proc/1/comm")
			out, err := cmd.CombinedOutput()
			if err != nil {
				return fmt.Sprintf("%v %s", err, out)
			}
			return strings.TrimSpace(string(out))
		}, time.Minute, time.Second).Should(Equal("postgres"))
		Eventually(func() error {
			return exec.Command("docker", "exec", id, "pg_isready", "-h", "localhost", "-U", "testuser", "-d", "mission_control").Run()
		}, time.Minute, time.Second).Should(Succeed())
		result, err := exec.Command("docker", "exec", "-e", "PGPASSWORD="+password, id,
			"psql", "-XAtq", "-v", "ON_ERROR_STOP=1", "-h", "localhost", "-U", "testuser", "-d", "mission_control",
			"-c", "SELECT current_database(), current_user",
			"-c", "CREATE TABLE test_table (id serial PRIMARY KEY, data text)",
			"-c", "INSERT INTO test_table (data) VALUES ('test data')",
			"-c", "SELECT data FROM test_table WHERE id=1").CombinedOutput()
		Expect(err).NotTo(HaveOccurred(), string(result))
		Expect(strings.TrimSpace(string(result))).To(Equal("mission_control|testuser\ntest data"))
	})
})
