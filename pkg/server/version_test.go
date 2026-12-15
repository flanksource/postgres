package server

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/flanksource/postgres/pkg/extensions"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

func TestVersionPolicy(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "PostgreSQL version policy")
}

var _ = Describe("PostgreSQL image", func() {
	It("advertises Kyber under its SQL name without enabling it by default", func() {
		ext, ok := extensions.GetDefaultRegistry().Get("kyber")
		Expect(ok).To(BeTrue())
		Expect(ext.SQLName).To(Equal("kyber"))
		Expect(ext.Required).To(BeFalse())
		Expect((&Postgres{}).GetSupportedExtensions()).To(ContainElement("kyber"))
	})
	DescribeTable("rejects unsupported clusters before backup", func(source string, target int, reason string) {
		dir := GinkgoT().TempDir()
		Expect(os.WriteFile(filepath.Join(dir, "PG_VERSION"), []byte(source), 0600)).To(Succeed())
		p := Postgres{DataDir: dir, BinDir: dir}
		Expect(p.Upgrade(target)).To(MatchError(ContainSubstring(reason)))
		entries, err := os.ReadDir(dir)
		Expect(err).NotTo(HaveOccurred())
		Expect(entries).To(HaveLen(1))
	}, Entry("14", "14", 19, "previous image"), Entry("15", "15", 15, "previous image"), Entry("downgrade", "19", 18, "downgrade"), Entry("future target", "16", 20, "16-19"))
	It("backs up cluster files outside the backup tree and refuses to overwrite them", func() {
		dir := GinkgoT().TempDir()
		p := Postgres{DataDir: dir}
		Expect(os.WriteFile(filepath.Join(dir, "PG_VERSION"), []byte("16"), 0600)).To(Succeed())
		dest := filepath.Join(dir, "backups", "data-16")
		Expect(p.backupDataDirectory(dest)).To(Succeed())
		Expect(os.ReadFile(filepath.Join(dest, "PG_VERSION"))).To(Equal([]byte("16")))
		Expect(filepath.Join(dest, "backups")).NotTo(BeADirectory())
		Expect(p.backupDataDirectory(dest)).To(HaveOccurred())
	})
})
