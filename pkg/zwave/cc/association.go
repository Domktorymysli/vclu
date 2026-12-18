package cc

import "fmt"

// Association and Multi Channel Association command ids (same numbers in both classes).
const (
	AssociationCmdSet             byte = 0x01
	AssociationCmdGet             byte = 0x02
	AssociationCmdReport          byte = 0x03
	AssociationCmdRemove          byte = 0x04
	AssociationCmdGroupingsGet    byte = 0x05
	AssociationCmdGroupingsReport byte = 0x06
)

// multiChannelMarker separates node IDs from endpoint destinations.
const multiChannelMarker byte = 0x00

// EndpointDest is a Multi Channel Association destination. With BitAddress, Endpoint is
// a mask of endpoints 1..7.
type EndpointDest struct {
	Node       byte
	Endpoint   byte
	BitAddress bool
}

type AssociationReport struct {
	Group           byte
	MaxNodes        byte
	ReportsToFollow byte
	Nodes           []byte
}

func (AssociationReport) CC() byte  { return Association }
func (AssociationReport) Cmd() byte { return AssociationCmdReport }

type AssociationGroupingsReport struct{ Groups byte }

func (AssociationGroupingsReport) CC() byte  { return Association }
func (AssociationGroupingsReport) Cmd() byte { return AssociationCmdGroupingsReport }

type MultiChannelAssociationReport struct {
	Group           byte
	MaxNodes        byte
	ReportsToFollow byte
	Nodes           []byte
	Endpoints       []EndpointDest
}

func (MultiChannelAssociationReport) CC() byte  { return MultiChannelAssociation }
func (MultiChannelAssociationReport) Cmd() byte { return AssociationCmdReport }

type MultiChannelAssociationGroupingsReport struct{ Groups byte }

func (MultiChannelAssociationGroupingsReport) CC() byte  { return MultiChannelAssociation }
func (MultiChannelAssociationGroupingsReport) Cmd() byte { return AssociationCmdGroupingsReport }

func splitDestinations(p []byte) (nodes []byte, eps []EndpointDest, err error) {
	i := 0
	for ; i < len(p) && p[i] != multiChannelMarker; i++ {
		nodes = append(nodes, p[i])
	}
	if i == len(p) {
		return nodes, nil, nil
	}
	rest := p[i+1:]
	if len(rest)%2 != 0 {
		return nil, nil, fmt.Errorf("%w: odd endpoint destination list", ErrTruncated)
	}
	for j := 0; j < len(rest); j += 2 {
		eps = append(eps, EndpointDest{Node: rest[j], Endpoint: rest[j+1] & 0x7F, BitAddress: rest[j+1]&0x80 != 0})
	}
	return nodes, eps, nil
}

func init() {
	register(Association, map[byte]decoder{
		AssociationCmdReport: func(p []byte) (Report, error) {
			if err := need(p, 3); err != nil {
				return nil, err
			}
			return AssociationReport{Group: p[0], MaxNodes: p[1], ReportsToFollow: p[2], Nodes: clone(p[3:])}, nil
		},
		AssociationCmdGroupingsReport: func(p []byte) (Report, error) {
			if err := need(p, 1); err != nil {
				return nil, err
			}
			return AssociationGroupingsReport{Groups: p[0]}, nil
		},
	})
	register(MultiChannelAssociation, map[byte]decoder{
		AssociationCmdReport: func(p []byte) (Report, error) {
			if err := need(p, 3); err != nil {
				return nil, err
			}
			nodes, eps, err := splitDestinations(p[3:])
			if err != nil {
				return nil, err
			}
			return MultiChannelAssociationReport{Group: p[0], MaxNodes: p[1], ReportsToFollow: p[2],
				Nodes: nodes, Endpoints: eps}, nil
		},
		AssociationCmdGroupingsReport: func(p []byte) (Report, error) {
			if err := need(p, 1); err != nil {
				return nil, err
			}
			return MultiChannelAssociationGroupingsReport{Groups: p[0]}, nil
		},
	})
}

func AssociationSet(group byte, nodes ...byte) []byte {
	return append(cmd(Association, AssociationCmdSet, group), nodes...)
}

// AssociationRemove removes nodes from a group; no nodes removes all (group 0: all groups, v2).
func AssociationRemove(group byte, nodes ...byte) []byte {
	return append(cmd(Association, AssociationCmdRemove, group), nodes...)
}

func AssociationGet(group byte) []byte { return cmd(Association, AssociationCmdGet, group) }
func AssociationGroupingsGet() []byte  { return cmd(Association, AssociationCmdGroupingsGet) }

func multiChannelDest(c, group byte, nodes []byte, eps []EndpointDest) []byte {
	b := append(cmd(MultiChannelAssociation, c, group), nodes...)
	if len(eps) == 0 {
		return b
	}
	b = append(b, multiChannelMarker)
	for _, e := range eps {
		b = append(b, e.Node, e.Endpoint&0x7F|boolBit(e.BitAddress, 7))
	}
	return b
}

// MultiChannelAssociationSet adds node and endpoint destinations to a group.
func MultiChannelAssociationSet(group byte, nodes []byte, eps []EndpointDest) []byte {
	return multiChannelDest(AssociationCmdSet, group, nodes, eps)
}

func MultiChannelAssociationRemove(group byte, nodes []byte, eps []EndpointDest) []byte {
	return multiChannelDest(AssociationCmdRemove, group, nodes, eps)
}

func MultiChannelAssociationGet(group byte) []byte {
	return cmd(MultiChannelAssociation, AssociationCmdGet, group)
}

func MultiChannelAssociationGroupingsGet() []byte {
	return cmd(MultiChannelAssociation, AssociationCmdGroupingsGet)
}
