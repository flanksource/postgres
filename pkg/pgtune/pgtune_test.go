package pgtune

import (
	"testing"

	"github.com/flanksource/postgres/pkg/sysinfo"
	"github.com/flanksource/postgres/pkg/utils"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

func TestTuning(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "PostgreSQL tuning")
}

var _ = DescribeTable("Web connections", func(memory uint64, requested, expected int) {
	params, err := CalculateOptimalConfig(&TuningConfig{
		Resources: sysinfo.Resources{Memory: memory, CPUs: 2},
		DBType:    sysinfo.DBTypeWeb, MaxConnections: requested,
	})
	Expect(err).NotTo(HaveOccurred())
	Expect(params.MaxConnections).To(Equal(expected))
},
	Entry("limits automatic connections to available memory", uint64(utils.GB), 0, 64),
	Entry("uses the workload recommendation with sufficient memory", uint64(4*utils.GB), 0, 200),
	Entry("respects an explicit limit", uint64(utils.GB), 80, 80),
)
