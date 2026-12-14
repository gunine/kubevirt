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

package admitter_test

import (
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	k8sfield "k8s.io/apimachinery/pkg/util/validation/field"

	v1 "kubevirt.io/api/core/v1"

	"kubevirt.io/kubevirt/pkg/libvmi"
	"kubevirt.io/kubevirt/pkg/network/admitter"
)

var _ = Describe("Validate multi-source networks", func() {
	const (
		netName     = "sriov-net"
		nadName     = "vf-nad"
		claimName   = "gpu-vf"
		vfRequest   = "vf"
		gpuRequest  = "gpu"
		templateRef = "gpu-vf-template"
	)

	gpuVFClaim := v1.VirtualMachineInstanceResourceClaim{Name: claimName, ResourceClaimTemplateName: new(templateRef)}

	gatesOn := stubClusterConfigChecker{networkDRAEnabled: true, multiSourceNetworksEnabled: true}

	newVMI := func(network *v1.Network, iface v1.Interface, opts ...libvmi.Option) *v1.VirtualMachineInstance {
		return libvmi.New(append([]libvmi.Option{
			libvmi.WithInterface(*v1.DefaultMasqueradeNetworkInterface()),
			libvmi.WithNetwork(v1.DefaultPodNetwork()),
			libvmi.WithInterface(iface),
			libvmi.WithNetwork(network),
			libvmi.WithResourceClaim(gpuVFClaim),
		}, opts...)...)
	}

	sriovIface := libvmi.NewInterface(netName, libvmi.WithSRIOVBinding())

	validate := func(vmi *v1.VirtualMachineInstance, checker stubClusterConfigChecker) []metav1.StatusCause {
		return admitter.NewValidator(k8sfield.NewPath("fake"), &vmi.Spec, checker).Validate()
	}

	DescribeTable("should accept a claim-backed Multus network", func(checker stubClusterConfigChecker) {
		vmi := newVMI(libvmi.ClaimBackedMultusNetwork(netName, nadName, claimName, vfRequest), sriovIface)
		Expect(validate(vmi, checker)).To(BeEmpty())
	},
		Entry("when both gates are enabled", gatesOn),
		Entry("when only the MultiSourceNetworks gate is enabled", stubClusterConfigChecker{multiSourceNetworksEnabled: true}),
	)

	It("should accept a claim-backed Multus network alongside a regular Multus network", func() {
		vmi := newVMI(libvmi.ClaimBackedMultusNetwork(netName, nadName, claimName, vfRequest), sriovIface,
			libvmi.WithInterface(libvmi.NewInterface("dp-sriov", libvmi.WithSRIOVBinding())),
			libvmi.WithNetwork(libvmi.MultusNetwork("dp-sriov", "dp-sriov-nad")),
		)
		Expect(validate(vmi, gatesOn)).To(BeEmpty())
	})

	It("should accept two claim-backed Multus networks with different requests of the same claim on different NADs", func() {
		vmi := newVMI(libvmi.ClaimBackedMultusNetwork(netName, nadName, claimName, vfRequest), sriovIface,
			libvmi.WithInterface(libvmi.NewInterface("sriov-net2", libvmi.WithSRIOVBinding())),
			libvmi.WithNetwork(libvmi.ClaimBackedMultusNetwork("sriov-net2", "vf-nad2", claimName, "vf2")),
		)
		Expect(validate(vmi, gatesOn)).To(BeEmpty())
	})

	It("should accept a claim-backed and a regular Multus network on the same NAD", func() {
		vmi := newVMI(libvmi.ClaimBackedMultusNetwork(netName, nadName, claimName, vfRequest), sriovIface,
			libvmi.WithInterface(libvmi.NewInterface("dp-sriov", libvmi.WithSRIOVBinding())),
			libvmi.WithNetwork(libvmi.MultusNetwork("dp-sriov", nadName)),
		)
		Expect(validate(vmi, gatesOn)).To(BeEmpty())
	})

	It("should reject two claim-backed Multus networks on the same NAD", func() {
		vmi := newVMI(libvmi.ClaimBackedMultusNetwork(netName, nadName, claimName, vfRequest), sriovIface,
			libvmi.WithInterface(libvmi.NewInterface("sriov-net2", libvmi.WithSRIOVBinding())),
			libvmi.WithNetwork(libvmi.ClaimBackedMultusNetwork("sriov-net2", nadName, claimName, "vf2")),
		)
		Expect(validate(vmi, gatesOn)).To(Equal([]metav1.StatusCause{{
			Type: metav1.CauseTypeFieldValueDuplicate,
			Message: `network "sriov-net2": NAD "vf-nad" is already used by claim-backed network "sriov-net"; ` +
				"each claim-backed network must use its own NAD",
			Field: "fake.networks[2].multus.networkName",
		}}))
	})

	DescribeTable("should reject", func(
		network *v1.Network,
		iface v1.Interface,
		checker stubClusterConfigChecker,
		expectedCauses []metav1.StatusCause,
	) {
		vmi := newVMI(network, iface)
		Expect(validate(vmi, checker)).To(Equal(expectedCauses))
	},
		// R4-a
		Entry("multus + resourceClaim when the MultiSourceNetworks gate is disabled",
			libvmi.ClaimBackedMultusNetwork(netName, nadName, claimName, vfRequest),
			sriovIface,
			stubClusterConfigChecker{networkDRAEnabled: true},
			[]metav1.StatusCause{{
				Type: metav1.CauseTypeFieldValueInvalid,
				Message: `network "sriov-net" combines multus and resourceClaim sources ` +
					`but the MultiSourceNetworks feature gate is not enabled`,
				Field: "fake.networks[1]",
			}},
		),
		// R4-b
		Entry("multus.default + resourceClaim",
			&v1.Network{
				Name:          netName,
				Multus:        &v1.MultusNetwork{NetworkName: nadName, Default: true},
				ResourceClaim: &v1.ClaimRequest{ClaimName: claimName, RequestName: vfRequest},
			},
			sriovIface,
			gatesOn,
			[]metav1.StatusCause{
				{
					Type:    metav1.CauseTypeFieldValueInvalid,
					Message: "Pod network cannot be defined when Multus default network is defined",
					Field:   "fake.networks",
				},
				{
					Type: metav1.CauseTypeFieldValueNotSupported,
					Message: `network "sriov-net": combining a default multus network (multus.default: true) ` +
						`with resourceClaim is not supported`,
					Field: "fake.networks[1].multus.default",
				},
			},
		),
		Entry("pod + resourceClaim",
			&v1.Network{
				Name:          netName,
				Pod:           &v1.PodNetwork{},
				ResourceClaim: &v1.ClaimRequest{ClaimName: claimName, RequestName: vfRequest},
			},
			sriovIface,
			gatesOn,
			[]metav1.StatusCause{
				{
					Type:    metav1.CauseTypeFieldValueDuplicate,
					Message: "more than one interface is connected to a pod network in fake.interfaces",
					Field:   "fake.interfaces",
				},
				{
					Type:    metav1.CauseTypeFieldValueNotSupported,
					Message: `network "sriov-net": combining the pod source with other network sources is not supported`,
					Field:   "fake.networks[1]",
				},
			},
		),
		Entry("pod + multus + resourceClaim",
			&v1.Network{
				Name:          netName,
				Pod:           &v1.PodNetwork{},
				Multus:        &v1.MultusNetwork{NetworkName: nadName},
				ResourceClaim: &v1.ClaimRequest{ClaimName: claimName, RequestName: vfRequest},
			},
			sriovIface,
			gatesOn,
			[]metav1.StatusCause{
				{
					Type:    metav1.CauseTypeFieldValueDuplicate,
					Message: "more than one interface is connected to a pod network in fake.interfaces",
					Field:   "fake.interfaces",
				},
				{
					Type:    metav1.CauseTypeFieldValueNotSupported,
					Message: `network "sriov-net": combining the pod source with other network sources is not supported`,
					Field:   "fake.networks[1]",
				},
			},
		),
		// R4-c
		Entry("empty claimName",
			libvmi.ClaimBackedMultusNetwork(netName, nadName, "", vfRequest),
			sriovIface,
			gatesOn,
			[]metav1.StatusCause{{
				Type:    metav1.CauseTypeFieldValueRequired,
				Message: `network "sriov-net": resourceClaim.claimName is required`,
				Field:   "fake.networks[1].resourceClaim.claimName",
			}},
		),
		Entry("empty requestName",
			libvmi.ClaimBackedMultusNetwork(netName, nadName, claimName, ""),
			sriovIface,
			gatesOn,
			[]metav1.StatusCause{{
				Type:    metav1.CauseTypeFieldValueRequired,
				Message: `network "sriov-net": resourceClaim.requestName is required`,
				Field:   "fake.networks[1].resourceClaim.requestName",
			}},
		),
		Entry("claimName not in spec.resourceClaims",
			libvmi.ClaimBackedMultusNetwork(netName, nadName, "missing", vfRequest),
			sriovIface,
			gatesOn,
			[]metav1.StatusCause{{
				Type:    metav1.CauseTypeFieldValueNotFound,
				Message: `network references resourceClaim "missing" which is not defined in spec.resourceClaims`,
				Field:   "fake.networks[1].resourceClaim.claimName",
			}},
		),
		// R4-d
		Entry("a non-sriov binding",
			libvmi.ClaimBackedMultusNetwork(netName, nadName, claimName, vfRequest),
			libvmi.NewInterface(netName, libvmi.WithBridgeBinding()),
			gatesOn,
			[]metav1.StatusCause{{
				Type:    metav1.CauseTypeFieldValueInvalid,
				Message: `interface "sriov-net": a network that combines multus and resourceClaim sources requires the sriov binding`,
				Field:   "fake.domain.devices.interfaces[1]",
			}},
		),
		Entry("a binding plugin",
			libvmi.ClaimBackedMultusNetwork(netName, nadName, claimName, vfRequest),
			libvmi.NewInterface(netName, libvmi.WithBindingPlugin(v1.PluginBinding{Name: "netbinding"})),
			gatesOn,
			[]metav1.StatusCause{{
				Type:    metav1.CauseTypeFieldValueInvalid,
				Message: `interface "sriov-net": a network that combines multus and resourceClaim sources requires the sriov binding`,
				Field:   "fake.domain.devices.interfaces[1]",
			}},
		),
	)

	// R4-e (within networks; across GPUs/hostDevices is covered by pkg/dra/admitter)
	It("should reject two claim-backed Multus networks with the same claimName/requestName", func() {
		vmi := newVMI(libvmi.ClaimBackedMultusNetwork(netName, nadName, claimName, vfRequest), sriovIface,
			libvmi.WithInterface(libvmi.NewInterface("sriov-net2", libvmi.WithSRIOVBinding())),
			libvmi.WithNetwork(libvmi.ClaimBackedMultusNetwork("sriov-net2", "vf-nad2", claimName, vfRequest)),
		)
		Expect(validate(vmi, gatesOn)).To(Equal([]metav1.StatusCause{{
			Type:    metav1.CauseTypeFieldValueDuplicate,
			Message: `duplicate claimName/requestName combination "gpu-vf/vf"`,
			Field:   "fake.networks[2]",
		}}))
	})

	// R4-f
	It("should reject a claim-backed Multus network mixed with a DRA network", func() {
		vmi := newVMI(libvmi.ClaimBackedMultusNetwork(netName, nadName, claimName, vfRequest), sriovIface,
			libvmi.WithInterface(libvmi.NewInterface("dra-net", libvmi.WithBindingPlugin(v1.PluginBinding{Name: "netbinding"}))),
			libvmi.WithNetwork(libvmi.DRANetwork("dra-net", claimName, "vf2")),
		)
		Expect(validate(vmi, gatesOn)).To(Equal([]metav1.StatusCause{{
			Type:    metav1.CauseTypeFieldValueInvalid,
			Message: "mixing Multus and DRA resourceClaim networks in the same VMI is not supported",
			Field:   "fake.networks",
		}}))
	})

	It("should not change validation of a DRA network (VEP #183)", func() {
		vmi := libvmi.New(
			libvmi.WithInterface(libvmi.NewInterface("dra-net", libvmi.WithBindingPlugin(v1.PluginBinding{Name: "netbinding"}))),
			libvmi.WithNetwork(libvmi.DRANetwork("dra-net", claimName, vfRequest)),
			libvmi.WithResourceClaim(gpuVFClaim),
		)
		Expect(validate(vmi, gatesOn)).To(BeEmpty())
	})
})
