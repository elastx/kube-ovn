package controller

import (
	"fmt"

	"k8s.io/klog/v2"

	kubeovnv1 "github.com/kubeovn/kube-ovn/pkg/apis/kubeovn/v1"
	"github.com/kubeovn/kube-ovn/pkg/util"
)

// natGatewayPort returns the router port of vpcName that the NAT rules of eip
// must leave through, or "" to leave OVN's NAT.gateway_port unset.
//
// Unset is right while eip lies inside the network of one of the router's
// distributed gateway ports: ovn-northd picks that port itself. An address
// routed to the router from outside every port's network (a public address
// pool on a transit external subnet) needs the port named, or northd drops
// the rule as soon as the router has a second distributed gateway port. The
// eip's external subnet opts in with util.NatGatewaySubnetAnnotation, naming
// the external subnet whose router port <vpc>-<subnet> carries the pool.
func (c *Controller) natGatewayPort(vpcName string, eip *kubeovnv1.OvnEip) (string, error) {
	subnetName := eip.Spec.ExternalSubnet
	if subnetName == "" {
		subnetName = c.config.ExternalGatewaySwitch
	}
	subnet, err := c.subnetsLister.Get(subnetName)
	if err != nil {
		klog.Errorf("failed to get external subnet %s of ovn eip %s: %v", subnetName, eip.Name, err)
		return "", err
	}
	gwSubnet := subnet.Annotations[util.NatGatewaySubnetAnnotation]
	if gwSubnet == "" {
		return "", nil
	}

	lrpName := fmt.Sprintf("%s-%s", vpcName, gwSubnet)
	lrp, err := c.OVNNbClient.GetLogicalRouterPort(lrpName, true)
	if err != nil {
		klog.Error(err)
		return "", err
	}
	if lrp == nil {
		// the vpc is not (yet) attached to the gateway subnet: retry
		err = fmt.Errorf("vpc %s has no router port %s on %s, the nat gateway subnet of external subnet %s (ovn eip %s)",
			vpcName, lrpName, gwSubnet, subnetName, eip.Name)
		klog.Error(err)
		return "", err
	}
	return lrpName, nil
}

// setNatGatewayPort applies natGatewayPort to one nat rule just written.
func (c *Controller) setNatGatewayPort(lrpName, vpcName, natType, externalIP, logicalIP string) error {
	if lrpName == "" {
		return nil
	}
	if err := c.OVNNbClient.SetNatGatewayPort(vpcName, natType, externalIP, logicalIP, lrpName); err != nil {
		klog.Errorf("failed to set gateway port %s of %s %s -> %s on %s: %v", lrpName, natType, externalIP, logicalIP, vpcName, err)
		return err
	}
	return nil
}
