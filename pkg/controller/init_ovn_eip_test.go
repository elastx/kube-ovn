package controller

import (
	"testing"

	"github.com/stretchr/testify/require"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	kubeovnv1 "github.com/kubeovn/kube-ovn/pkg/apis/kubeovn/v1"
	"github.com/kubeovn/kube-ovn/pkg/ipam"
)

func ovnEip(name, subnet, v4, v6 string) *kubeovnv1.OvnEip {
	return &kubeovnv1.OvnEip{
		ObjectMeta: metav1.ObjectMeta{Name: name},
		Spec:       kubeovnv1.OvnEipSpec{ExternalSubnet: subnet, V4Ip: v4, V6Ip: v6, Type: "lrp"},
		Status:     kubeovnv1.OvnEipStatus{V4Ip: v4, V6Ip: v6, Ready: true},
	}
}

// A controller restart rebuilds IPAM from the CRs. Every address an existing
// OVN EIP holds must be reserved again, or the next allocation on that subnet
// hands the same address to a second EIP (two router ports, one address).
func TestInitIPAMFromOvnEipsAfterRestart(t *testing.T) {
	const (
		v6Subnet = "external-v6"
		dsSubnet = "external-ds"
	)
	existing := []*kubeovnv1.OvnEip{
		// v6-only lrp EIPs, as created for a VPC's external-v6 router port
		ovnEip("vpc-a-external-v6", v6Subnet, "", "2001:db8::2"),
		ovnEip("vpc-b-external-v6", v6Subnet, "", "2001:db8::3"),
		ovnEip("vpc-c-external-v6", v6Subnet, "", "2001:db8::4"),
		// a dual-stack EIP
		ovnEip("vpc-d-external-ds", dsSubnet, "198.51.100.2", "2001:db8:1::2"),
		// an EIP not yet allocated: nothing to reserve, must not fail the init
		ovnEip("vpc-e-external-v6", v6Subnet, "", ""),
	}
	fc, err := newFakeControllerWithOptions(t, &FakeControllerOptions{OvnEips: existing})
	require.NoError(t, err)
	ctrl := fc.fakeController

	// the restarted controller starts with an empty IPAM
	ctrl.ipam = ipam.NewIPAM()
	require.NoError(t, ctrl.ipam.AddOrUpdateSubnet(v6Subnet, "2001:db8::/120", "2001:db8::1", nil))
	require.NoError(t, ctrl.ipam.AddOrUpdateSubnet(dsSubnet, "198.51.100.0/28,2001:db8:1::/124", "198.51.100.1,2001:db8:1::1", nil))

	require.NoError(t, ctrl.initIPAMFromOvnEips())

	held := map[string]string{}
	for _, e := range existing {
		for _, a := range []string{e.Status.V4Ip, e.Status.V6Ip} {
			if a == "" {
				continue
			}
			owner, assigned := ctrl.ipam.IsIPAssignedToOtherPod(a, e.Spec.ExternalSubnet, "someone-else")
			require.Truef(t, assigned, "%s of %s is not reserved after restart", a, e.Name)
			require.Equal(t, e.Name, owner)
			held[a] = e.Name
		}
	}

	// new EIPs allocated after the restart never get an address already held
	for i := range 8 {
		name := "new-v6-" + string(rune('a'+i))
		_, v6, _, err := ctrl.ipam.GetRandomAddress(name, name, nil, v6Subnet, "", nil, true)
		require.NoError(t, err)
		require.NotContainsf(t, held, v6, "%s handed out again to %s, already held by %s", v6, name, held[v6])
		held[v6] = name
	}
	for i := range 4 {
		name := "new-ds-" + string(rune('a'+i))
		v4, v6, _, err := ctrl.ipam.GetRandomAddress(name, name, nil, dsSubnet, "", nil, true)
		require.NoError(t, err)
		require.NotContains(t, held, v4)
		require.NotContains(t, held, v6)
		held[v4], held[v6] = name, name
	}
}
