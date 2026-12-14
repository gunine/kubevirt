/*
 * This file is part of the KubeVirt project
 *
 * Licensed under the Apache License, Version 2.0 (the "License");
 * you may not use this file except in compliance with the License.
 * You may obtain a copy of the License at
 *
 *     http://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing, software
 * distributed under the License is distributed on an "AS IS" BASIS,
 * WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 * See the License for the specific language governing permissions and
 * limitations under the License.
 *
 * Copyright The KubeVirt Authors.
 *
 */

package vmispec_test

import (
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	v1 "kubevirt.io/api/core/v1"

	"kubevirt.io/kubevirt/pkg/libvmi"
	"kubevirt.io/kubevirt/pkg/network/vmispec"
)

var _ = Describe("Network", func() {
	podNetwork := createPodNetwork("default")
	draNetwork := *libvmi.DRANetwork("dra-net", "sriov", "vf1")
	multusDefaultNetwork := createMultusDefaultNetwork("network0", "default/nad0")
	multusSecondaryNetwork1 := createMultusSecondaryNetwork("network1", "default/nad1")
	multusSecondaryNetwork2 := createMultusSecondaryNetwork("network2", "default/nad2")
	multusSecondaryNetwork3 := createMultusSecondaryNetwork("network3", "default/nad3")
	DescribeTable("should return only Multus non-default networks", func(inputNetworks, expectFilteredNetworks []v1.Network) {
		filteredNetworks := vmispec.FilterMultusNonDefaultNetworks(inputNetworks)
		genericFilteredNetworks := vmispec.FilterNetworksSpec(inputNetworks, vmispec.IsSecondaryMultusNetwork)

		Expect(filteredNetworks).To(Equal(genericFilteredNetworks))
		Expect(filteredNetworks).To(Equal(expectFilteredNetworks))
	},
		Entry("when there are no networks", []v1.Network{}, nil),
		Entry("when there is only the pod network", []v1.Network{podNetwork}, nil),
		Entry("when there is only a default Multus network", []v1.Network{multusDefaultNetwork}, nil),
		Entry("when there are default and non-default Multus networks",
			[]v1.Network{
				multusDefaultNetwork,
				multusSecondaryNetwork1,
				multusSecondaryNetwork2,
				multusSecondaryNetwork3,
			},
			[]v1.Network{
				multusSecondaryNetwork1,
				multusSecondaryNetwork2,
				multusSecondaryNetwork3,
			}),
	)

	DescribeTable("should detect whether any network uses DRA", func(inputNetworks []v1.Network, expected bool) {
		Expect(vmispec.HasDRANetwork(inputNetworks)).To(Equal(expected))
	},
		Entry("when there are no networks", []v1.Network{}, false),
		Entry("when there are only pod and multus networks", []v1.Network{podNetwork, multusSecondaryNetwork1}, false),
		Entry("when there is a DRA network", []v1.Network{podNetwork, draNetwork}, true),
	)

	DescribeTable("should fail to return the default network", func(inputNetworks []v1.Network) {
		Expect(vmispec.LookUpDefaultNetwork(inputNetworks)).To(BeNil())
	},
		Entry("when there are no networks", []v1.Network{}),
		Entry("when there are no default networks", []v1.Network{multusSecondaryNetwork1, multusSecondaryNetwork2}),
		Entry("when there is only a DRA network", []v1.Network{draNetwork}),
		Entry("when there are only DRA and secondary Multus networks", []v1.Network{draNetwork, multusSecondaryNetwork1}),
	)
	DescribeTable("should succeed to return the default network", func(inputNetworks []v1.Network, expectNetwork *v1.Network) {
		Expect(vmispec.LookUpDefaultNetwork(inputNetworks)).To(Equal(expectNetwork))
	},
		Entry("when there is a default pod network",
			[]v1.Network{
				podNetwork,
				multusSecondaryNetwork1,
				multusSecondaryNetwork2,
			},
			&podNetwork,
		),
		Entry("when there is a multus default network",
			[]v1.Network{
				multusDefaultNetwork,
				multusSecondaryNetwork1,
				multusSecondaryNetwork2,
			},
			&multusDefaultNetwork,
		),
		Entry("when a DRA network appears before pod network",
			[]v1.Network{
				draNetwork,
				podNetwork,
				multusSecondaryNetwork1,
			},
			&podNetwork,
		),
	)

	Describe("Extract DRA network tuples", func() {
		It("should extract first index per valid tuple only", func() {
			spec := &v1.VirtualMachineInstanceSpec{
				Networks: []v1.Network{
					{
						Name: "dra-1",
						ResourceClaim: &v1.ClaimRequest{
							ClaimName:   "claim1",
							RequestName: "vf",
						},
					},
					{
						Name: "dra-dup",
						ResourceClaim: &v1.ClaimRequest{
							ClaimName:   "claim1",
							RequestName: "vf",
						},
					},
					{
						Name: "dra-invalid",
						ResourceClaim: &v1.ClaimRequest{
							ClaimName: "claim2",
						},
					},
					{
						Name: "pod-net",
						Pod:  &v1.PodNetwork{},
					},
				},
			}

			tuples := vmispec.ExtractDRANetworkClaimRequestTuples(spec)
			Expect(tuples).To(Equal(map[string]int{
				"claim1/vf": 0,
			}))
		})

		It("should return empty tuple map when no valid tuples exist", func() {
			spec := &v1.VirtualMachineInstanceSpec{
				Networks: []v1.Network{
					{
						Name: "dra-net",
						ResourceClaim: &v1.ClaimRequest{
							ClaimName: "claim1",
						},
					},
				},
			}

			tuples := vmispec.ExtractDRANetworkClaimRequestTuples(spec)
			Expect(tuples).To(BeEmpty())
		})

		It("should return empty tuple map when no DRA networks exist", func() {
			spec := &v1.VirtualMachineInstanceSpec{
				Networks: []v1.Network{
					*v1.DefaultPodNetwork(),
				},
			}

			tuples := vmispec.ExtractDRANetworkClaimRequestTuples(spec)
			Expect(tuples).To(BeEmpty())
		})
	})

	Context("multi-source networks", func() {
		claimBacked := *libvmi.ClaimBackedMultusNetwork("sriov-net", "vf-nad", "gpu-vf", "vf")
		claimBackedDefault := v1.Network{
			Name:          "default-dra",
			Multus:        &v1.MultusNetwork{NetworkName: "nad", Default: true},
			ResourceClaim: &v1.ClaimRequest{ClaimName: "gpu-vf", RequestName: "vf"},
		}
		podWithClaim := v1.Network{
			Name:          "pod-dra",
			Pod:           &v1.PodNetwork{},
			ResourceClaim: &v1.ClaimRequest{ClaimName: "gpu-vf", RequestName: "vf"},
		}

		DescribeTable("classification", func(net v1.Network, isDRA, isClaimBackedMultus, isSecondaryMultus bool) {
			Expect(vmispec.IsDRANetwork(net)).To(Equal(isDRA))
			Expect(vmispec.IsClaimBackedMultusNetwork(net)).To(Equal(isClaimBackedMultus))
			Expect(vmispec.IsSecondaryMultusNetwork(net)).To(Equal(isSecondaryMultus))
		},
			Entry("pod network", podNetwork, false, false, false),
			Entry("multus secondary network", multusSecondaryNetwork1, false, false, true),
			Entry("multus default network", multusDefaultNetwork, false, false, false),
			Entry("DRA network", draNetwork, true, false, false),
			Entry("multus + resourceClaim network", claimBacked, false, true, true),
			Entry("multus default + resourceClaim network", claimBackedDefault, false, false, false),
			Entry("pod + resourceClaim network", podWithClaim, false, false, false),
		)

		DescribeTable("NetworkClaimRequest", func(net v1.Network, expected *v1.ClaimRequest) {
			Expect(vmispec.NetworkClaimRequest(net)).To(Equal(expected))
		},
			Entry("DRA network", draNetwork, &v1.ClaimRequest{ClaimName: "sriov", RequestName: "vf1"}),
			Entry("claim-backed Multus network", claimBacked, &v1.ClaimRequest{ClaimName: "gpu-vf", RequestName: "vf"}),
			Entry("multus secondary network", multusSecondaryNetwork1, nil),
			Entry("multus default + resourceClaim network", claimBackedDefault, nil),
			Entry("pod + resourceClaim network", podWithClaim, nil),
		)

		It("HasDRANetwork should not count claim-backed Multus networks", func() {
			Expect(vmispec.HasDRANetwork([]v1.Network{podNetwork, claimBacked})).To(BeFalse())
			Expect(vmispec.HasClaimBackedMultusNetwork([]v1.Network{podNetwork, claimBacked})).To(BeTrue())
			Expect(vmispec.HasClaimBackedMultusNetwork([]v1.Network{podNetwork, draNetwork})).To(BeFalse())
		})

		It("should filter claim-backed Multus networks as Multus non-default networks", func() {
			Expect(vmispec.FilterMultusNonDefaultNetworks([]v1.Network{podNetwork, claimBacked, draNetwork})).
				To(Equal([]v1.Network{claimBacked}))
		})

		It("should extract tuples per network kind", func() {
			spec := &v1.VirtualMachineInstanceSpec{Networks: []v1.Network{
				podNetwork,
				claimBacked,
				draNetwork,
				*libvmi.ClaimBackedMultusNetwork("sriov-dup", "vf-nad", "gpu-vf", "vf"),
				*libvmi.ClaimBackedMultusNetwork("sriov-invalid", "vf-nad", "gpu-vf", ""),
			}}
			Expect(vmispec.ExtractClaimBackedMultusNetworkClaimRequestTuples(spec)).To(Equal(map[string]int{"gpu-vf/vf": 1}))
			Expect(vmispec.ExtractDRANetworkClaimRequestTuples(spec)).To(Equal(map[string]int{"sriov/vf1": 2}))
		})
	})
})

func createMultusSecondaryNetwork(name, networkName string) v1.Network {
	return createMultusNetwork(name, networkName)
}

func createMultusDefaultNetwork(name, networkName string) v1.Network {
	multusNetwork := createMultusNetwork(name, networkName)
	multusNetwork.Multus.Default = true
	return multusNetwork
}

func createMultusNetwork(name, networkName string) v1.Network {
	return v1.Network{
		Name: name,
		Multus: &v1.MultusNetwork{
			NetworkName: networkName,
		},
	}
}

func createPodNetwork(name string) v1.Network {
	return v1.Network{
		Name: name,
		Pod:  &v1.PodNetwork{},
	}
}
