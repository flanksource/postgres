package helm

import (
	"fmt"
	"os"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("PostgreSQL Helm chart", func() {
	const release = "postgres-test"
	var namespace string
	BeforeEach(func() {
		prefix := os.Getenv("TEST_NAMESPACE")
		if prefix == "" {
			prefix = release
		}
		namespace = fmt.Sprintf("%s-%d", prefix, time.Now().UnixNano())
		run("kubectl", "create", "namespace", namespace)
		DeferCleanup(func() {
			if CurrentSpecReport().Failed() {
				printPodLogs(namespace, "app.kubernetes.io/name=postgres")
			}
			if os.Getenv("SKIP_CLEANUP") != "true" {
				run("kubectl", "delete", "namespace", namespace, "--wait=false")
			}
		})
	})

	deploy := func(operation string, values ...string) {
		args := []string{operation, release, "../../chart", "-n", namespace, "--wait", "--timeout", "5m"}
		run("helm", append(args, values...)...)
		run("kubectl", "-n", namespace, "rollout", "status", "statefulset/"+release, "--timeout=5m")
	}
	sql := func(query string) string {
		return run("kubectl", "-n", namespace, "exec", release+"-0", "-c", "postgresql", "--",
			"psql", "-XAtq", "-v", "ON_ERROR_STOP=1", "-U", "postgres", "-d", "postgres", "-c", query)
	}

	It("installs one ready replica with the default settings", func() {
		deploy("install")
		Expect(run("kubectl", "-n", namespace, "get", "statefulset", release, "-o", "jsonpath={.status.readyReplicas}")).To(Equal("1"))
		Expect(run("kubectl", "-n", namespace, "get", "secret", "postgres-password", "-o", "jsonpath={.data.password}")).NotTo(BeEmpty())
		Expect(sql("SELECT version()")).To(ContainSubstring("PostgreSQL 19."))
		Expect(sql("SHOW max_connections")).To(Equal("200"))
		Expect(sql("SHOW shared_buffers")).To(Equal("1GB"))
	})

	It("preserves data across a PostgreSQL 16 to 19 upgrade", func() {
		deploy("install", "--set-string", "version=16")
		Expect(sql("SELECT version()")).To(ContainSubstring("PostgreSQL 16."))
		sql("CREATE TABLE test_upgrade (id serial PRIMARY KEY, data text); INSERT INTO test_upgrade (data) VALUES ('test1'), ('test2'), ('test3')")
		const rows = "SELECT data FROM test_upgrade ORDER BY id"
		Expect(sql(rows)).To(Equal("test1\ntest2\ntest3"))
		deploy("upgrade", "--set-string", "version=19")
		Expect(sql("SELECT version()")).To(ContainSubstring("PostgreSQL 19."))
		Expect(sql(rows)).To(Equal("test1\ntest2\ntest3"))
	})

	It("tunes PostgreSQL for a 1 GiB container", func() {
		deploy("install", "--set-string", "resources.limits.memory=1Gi,resources.limits.cpu=500m")
		Expect(sql("SHOW shared_buffers")).To(Equal("256MB"))
		Expect(sql("SHOW max_connections")).To(Equal("64"))
	})
})
