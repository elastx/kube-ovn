package controller

import (
	"testing"

	"github.com/stretchr/testify/require"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	kubeovnv1 "github.com/kubeovn/kube-ovn/pkg/apis/kubeovn/v1"
	"github.com/kubeovn/kube-ovn/pkg/ovsdb/ovnnb"
	"github.com/kubeovn/kube-ovn/pkg/util"
)

func TestNatGatewayPort(t *testing.T) {
	transit := &kubeovnv1.Subnet{
		ObjectMeta: metav1.ObjectMeta{Name: "external"},
		Spec:       kubeovnv1.SubnetSpec{CIDRBlock: "100.64.10.0/24"},
	}
	pool := &kubeovnv1.Subnet{
		ObjectMeta: metav1.ObjectMeta{
			Name:        "public-pool-a",
			Annotations: map[string]string{util.NatGatewaySubnetAnnotation: "external"},
		},
		Spec: kubeovnv1.SubnetSpec{CIDRBlock: "198.51.100.0/24"},
	}
	fc, err := newFakeControllerWithOptions(t, &FakeControllerOptions{Subnets: []*kubeovnv1.Subnet{transit, pool}})
	require.NoError(t, err)
	c := fc.fakeController
	c.config.ExternalGatewaySwitch = "external"
	eip := func(subnet string) *kubeovnv1.OvnEip {
		return &kubeovnv1.OvnEip{ObjectMeta: metav1.ObjectMeta{Name: "eip-" + subnet}, Spec: kubeovnv1.OvnEipSpec{ExternalSubnet: subnet}}
	}

	t.Run("subnet without the annotation leaves gateway_port to northd", func(t *testing.T) {
		port, err := c.natGatewayPort("vpc1", eip("external"))
		require.NoError(t, err)
		require.Empty(t, port)
	})

	t.Run("eip without a subnet uses the default external subnet", func(t *testing.T) {
		port, err := c.natGatewayPort("vpc1", eip(""))
		require.NoError(t, err)
		require.Empty(t, port)
	})

	t.Run("pool subnet names the vpc's port on the gateway subnet", func(t *testing.T) {
		fc.mockOvnClient.EXPECT().GetLogicalRouterPort("vpc1-external", true).
			Return(&ovnnb.LogicalRouterPort{Name: "vpc1-external"}, nil)
		port, err := c.natGatewayPort("vpc1", eip("public-pool-a"))
		require.NoError(t, err)
		require.Equal(t, "vpc1-external", port)
	})

	t.Run("vpc not attached to the gateway subnet yet is an error to retry", func(t *testing.T) {
		fc.mockOvnClient.EXPECT().GetLogicalRouterPort("vpc2-external", true).Return(nil, nil)
		_, err := c.natGatewayPort("vpc2", eip("public-pool-a"))
		require.ErrorContains(t, err, "vpc2-external")
	})

	t.Run("unknown external subnet", func(t *testing.T) {
		_, err := c.natGatewayPort("vpc1", eip("nope"))
		require.Error(t, err)
	})

	t.Run("setNatGatewayPort is a no-op without a port and calls through with one", func(t *testing.T) {
		require.NoError(t, c.setNatGatewayPort("", "vpc1", ovnnb.NATTypeSNAT, "198.51.100.8", "10.0.0.0/24"))
		fc.mockOvnClient.EXPECT().SetNatGatewayPort("vpc1", ovnnb.NATTypeSNAT, "198.51.100.8", "10.0.0.0/24", "vpc1-external").Return(nil)
		require.NoError(t, c.setNatGatewayPort("vpc1-external", "vpc1", ovnnb.NATTypeSNAT, "198.51.100.8", "10.0.0.0/24"))
	})
}
