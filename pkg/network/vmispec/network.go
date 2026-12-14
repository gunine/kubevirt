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

package vmispec

import (
	"slices"

	v1 "kubevirt.io/api/core/v1"
)

func LookupNetworkByName(networks []v1.Network, name string) *v1.Network {
	for i := range networks {
		if networks[i].Name == name {
			return &networks[i]
		}
	}
	return nil
}

func LookupPodNetwork(networks []v1.Network) *v1.Network {
	for _, network := range networks {
		if network.Pod != nil {
			net := network
			return &net
		}
	}
	return nil
}

func FilterMultusNonDefaultNetworks(networks []v1.Network) []v1.Network {
	return FilterNetworksSpec(networks, IsSecondaryMultusNetwork)
}

func FilterNetworksSpec(nets []v1.Network, predicate func(i v1.Network) bool) []v1.Network {
	var filteredNets []v1.Network
	for _, net := range nets {
		if predicate(net) {
			filteredNets = append(filteredNets, net)
		}
	}
	return filteredNets
}

func LookUpDefaultNetwork(networks []v1.Network) *v1.Network {
	for i, network := range networks {
		if network.Pod != nil || (network.Multus != nil && network.Multus.Default) {
			return &networks[i]
		}
	}
	return nil
}

func IsSecondaryMultusNetwork(net v1.Network) bool {
	return net.Multus != nil && !net.Multus.Default
}

// IsDRANetwork reports whether the network is a DRA network (VEP #183):
// its only source is a resourceClaim.
// A network that combines a multus source with a resourceClaim is a Multus network, not a DRA network.
func IsDRANetwork(net v1.Network) bool {
	return net.NetworkSource.ResourceClaim != nil &&
		net.NetworkSource.Multus == nil &&
		net.NetworkSource.Pod == nil
}

func HasDRANetwork(networks []v1.Network) bool {
	return slices.ContainsFunc(networks, IsDRANetwork)
}

// IsClaimBackedMultusNetwork reports whether the network is a secondary (non-default) Multus network
// whose device is allocated through a resourceClaim on the same network.
// Such a network is still a secondary Multus network (see IsSecondaryMultusNetwork).
func IsClaimBackedMultusNetwork(net v1.Network) bool {
	return net.NetworkSource.Multus != nil &&
		!net.NetworkSource.Multus.Default &&
		net.NetworkSource.ResourceClaim != nil
}

func HasClaimBackedMultusNetwork(networks []v1.Network) bool {
	return slices.ContainsFunc(networks, IsClaimBackedMultusNetwork)
}

// NetworkClaimRequest returns the claim/request referenced by a DRA network
// or by a claim-backed Multus network, and nil for any other network.
func NetworkClaimRequest(net v1.Network) *v1.ClaimRequest {
	if IsDRANetwork(net) || IsClaimBackedMultusNetwork(net) {
		return net.NetworkSource.ResourceClaim
	}
	return nil
}

// ExtractDRANetworkClaimRequestTuples returns the first network index
// for each valid <claimName,requestName> tuple of DRA networks.
func ExtractDRANetworkClaimRequestTuples(spec *v1.VirtualMachineInstanceSpec) map[string]int {
	return extractNetworkClaimRequestTuples(spec, IsDRANetwork)
}

// ExtractClaimBackedMultusNetworkClaimRequestTuples returns the first network index
// for each valid <claimName,requestName> tuple of claim-backed Multus networks.
func ExtractClaimBackedMultusNetworkClaimRequestTuples(spec *v1.VirtualMachineInstanceSpec) map[string]int {
	return extractNetworkClaimRequestTuples(spec, IsClaimBackedMultusNetwork)
}

func extractNetworkClaimRequestTuples(spec *v1.VirtualMachineInstanceSpec, predicate func(v1.Network) bool) map[string]int {
	validPairFirstIndexByKey := map[string]int{}
	for idx, net := range spec.Networks {
		if !predicate(net) {
			continue
		}
		claimRequest := NetworkClaimRequest(net)
		if claimRequest == nil || claimRequest.ClaimName == "" || claimRequest.RequestName == "" {
			continue
		}

		key := claimRequest.ClaimName + "/" + claimRequest.RequestName
		if _, exists := validPairFirstIndexByKey[key]; !exists {
			validPairFirstIndexByKey[key] = idx
		}
	}

	return validPairFirstIndexByKey
}

func IndexNetworkSpecByName(networks []v1.Network) map[string]v1.Network {
	indexedNetworks := map[string]v1.Network{}
	for _, network := range networks {
		indexedNetworks[network.Name] = network
	}
	return indexedNetworks
}

func FilterNetworksByInterfaces(networks []v1.Network, interfaces []v1.Interface) []v1.Network {
	var nets []v1.Network
	networksByName := IndexNetworkSpecByName(networks)
	for _, iface := range interfaces {
		if net, exists := networksByName[iface.Name]; exists {
			nets = append(nets, net)
		}
	}
	return nets
}
