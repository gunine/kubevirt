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

package admitter

import (
	"fmt"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	k8sfield "k8s.io/apimachinery/pkg/util/validation/field"

	v1 "kubevirt.io/api/core/v1"

	"kubevirt.io/kubevirt/pkg/network/vmispec"
	"kubevirt.io/kubevirt/pkg/virt-config/featuregate"
)

type multiSourceNetworksConfigChecker interface {
	MultiSourceNetworksGateEnabled() bool
}

// validateMultiSourceNetworks validates networks that set a resourceClaim source together with another source.
// The only supported combination is a secondary (non-default) multus source with a resourceClaim source,
// called a claim-backed Multus network, and only when the MultiSourceNetworks feature gate is enabled.
//
// Multus pools the devices of a pod by resource name and hands them out in order, not by claim request.
// Claim-backed networks on one NAD share a resource name and could receive each other's device, so each
// claim-backed network of a VMI must use its own NAD.
func validateMultiSourceNetworks(
	field *k8sfield.Path,
	spec *v1.VirtualMachineInstanceSpec,
	checker multiSourceNetworksConfigChecker,
) []metav1.StatusCause {
	var causes []metav1.StatusCause
	tupleIdxByKey := vmispec.ExtractClaimBackedMultusNetworkClaimRequestTuples(spec)
	netNameByNAD := map[string]string{}
	for idx, net := range spec.Networks {
		if net.ResourceClaim == nil || countNetworkSources(net) < 2 {
			continue
		}
		netField := field.Child("networks").Index(idx)
		switch {
		case net.Pod != nil:
			causes = append(causes, metav1.StatusCause{
				Type:    metav1.CauseTypeFieldValueNotSupported,
				Message: fmt.Sprintf("network %q: combining the pod source with other network sources is not supported", net.Name),
				Field:   netField.String(),
			})
		case net.Multus.Default:
			causes = append(causes, metav1.StatusCause{
				Type: metav1.CauseTypeFieldValueNotSupported,
				Message: fmt.Sprintf(
					"network %q: combining a default multus network (multus.default: true) with resourceClaim is not supported",
					net.Name),
				Field: netField.Child("multus", "default").String(),
			})
		case !checker.MultiSourceNetworksGateEnabled():
			causes = append(causes, metav1.StatusCause{
				Type: metav1.CauseTypeFieldValueInvalid,
				Message: fmt.Sprintf(
					"network %q combines multus and resourceClaim sources but the %s feature gate is not enabled",
					net.Name, featuregate.MultiSourceNetworksGate),
				Field: netField.String(),
			})
		default:
			causes = append(causes, validateClaimBackedMultusNetwork(field, spec, idx, tupleIdxByKey)...)
			causes = append(causes, validateClaimBackedMultusNetworkNAD(netField, net, netNameByNAD)...)
		}
	}
	return causes
}

func validateClaimBackedMultusNetwork(
	field *k8sfield.Path,
	spec *v1.VirtualMachineInstanceSpec,
	idx int,
	tupleIdxByKey map[string]int,
) []metav1.StatusCause {
	var causes []metav1.StatusCause
	net := spec.Networks[idx]
	netField := field.Child("networks").Index(idx)

	causes = append(causes, validateClaimBackedMultusNetworkBinding(field, spec.Domain.Devices.Interfaces, net.Name)...)

	claimName, requestName := net.ResourceClaim.ClaimName, net.ResourceClaim.RequestName
	if claimName == "" {
		causes = append(causes, metav1.StatusCause{
			Type:    metav1.CauseTypeFieldValueRequired,
			Message: fmt.Sprintf("network %q: resourceClaim.claimName is required", net.Name),
			Field:   netField.Child("resourceClaim", "claimName").String(),
		})
	}
	if requestName == "" {
		causes = append(causes, metav1.StatusCause{
			Type:    metav1.CauseTypeFieldValueRequired,
			Message: fmt.Sprintf("network %q: resourceClaim.requestName is required", net.Name),
			Field:   netField.Child("resourceClaim", "requestName").String(),
		})
	}
	if claimName == "" || requestName == "" {
		return causes
	}

	causes = append(causes, validateDRANetworkClaimReference(field, idx, claimName, spec.ResourceClaims)...)
	causes = append(causes, validateDRAClaimRequestUniqueness(field, idx, claimName+"/"+requestName, tupleIdxByKey)...)
	return causes
}

// validateClaimBackedMultusNetworkNAD rejects a claim-backed network whose NAD is already used by another
// claim-backed network of the VMI. NAD names are compared as written, since the VMI namespace is not known here.
func validateClaimBackedMultusNetworkNAD(netField *k8sfield.Path, net v1.Network, netNameByNAD map[string]string) []metav1.StatusCause {
	nad := net.Multus.NetworkName
	if otherNetName, exists := netNameByNAD[nad]; exists {
		return []metav1.StatusCause{{
			Type: metav1.CauseTypeFieldValueDuplicate,
			Message: fmt.Sprintf(
				"network %q: NAD %q is already used by claim-backed network %q; each claim-backed network must use its own NAD",
				net.Name, nad, otherNetName),
			Field: netField.Child("multus", "networkName").String(),
		}}
	}
	netNameByNAD[nad] = net.Name
	return nil
}

func validateClaimBackedMultusNetworkBinding(field *k8sfield.Path, interfaces []v1.Interface, networkName string) []metav1.StatusCause {
	for idx := range interfaces {
		iface := interfaces[idx]
		if iface.Name != networkName {
			continue
		}
		if iface.SRIOV != nil {
			return nil
		}
		return []metav1.StatusCause{{
			Type: metav1.CauseTypeFieldValueInvalid,
			Message: fmt.Sprintf(
				"interface %q: a network that combines multus and resourceClaim sources requires the sriov binding",
				networkName),
			Field: field.Child("domain", "devices", "interfaces").Index(idx).String(),
		}}
	}
	// A missing interface is reported by validateNetworksAssignedToInterfaces.
	return nil
}
