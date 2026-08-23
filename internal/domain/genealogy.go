package domain

import (
	"fmt"
	"sort"
	"time"
)

type LotInput struct {
	RunID              string
	LotID              string
	QuantityMicrounits int64
	Sequence           int
	CreatedAt          time.Time
}

func (i LotInput) Validate() error {
	validation := &ValidationError{}
	if i.RunID == "" {
		validation.Add("run_id", "required", "run id is required")
	}
	if i.LotID == "" {
		validation.Add("lot_id", "required", "lot id is required")
	}
	if i.QuantityMicrounits <= 0 {
		validation.Add("quantity", "positive", "reserved quantity must be positive")
	}
	if i.Sequence < 1 {
		validation.Add("sequence", "positive", "sequence must be positive")
	}
	if i.CreatedAt.IsZero() {
		validation.Add("created_at", "required", "created time is required")
	}
	return validation.OrNil()
}

type GenealogyNode struct {
	Lot                     MaterialLot
	ProducedByRunID         string
	Depth                   int
	InputQuantityMicrounits int64
	Parents                 []string
	Children                []string
}

type Genealogy struct {
	RootLotID   string
	Nodes       []GenealogyNode
	GeneratedAt time.Time
	Truncated   bool
}

func (g Genealogy) Validate() error {
	if g.RootLotID == "" {
		return fmt.Errorf("%w: genealogy root is required", ErrInvalid)
	}
	if g.GeneratedAt.IsZero() {
		return fmt.Errorf("%w: genealogy generation time is required", ErrInvalid)
	}
	seen := map[string]struct{}{}
	rootFound := false
	for _, node := range g.Nodes {
		if node.Lot.ID == "" {
			return fmt.Errorf("%w: genealogy contains empty lot id", ErrInvalid)
		}
		if _, exists := seen[node.Lot.ID]; exists {
			return fmt.Errorf("%w: duplicate genealogy lot %s", ErrConflict, node.Lot.ID)
		}
		seen[node.Lot.ID] = struct{}{}
		rootFound = rootFound || node.Lot.ID == g.RootLotID
		if node.Depth < 0 {
			return fmt.Errorf("%w: negative genealogy depth", ErrInvalid)
		}
	}
	if !rootFound {
		return fmt.Errorf("%w: genealogy root lot is absent", ErrInvalid)
	}
	return nil
}

func (g Genealogy) Ordered() Genealogy {
	clone := g
	clone.Nodes = append([]GenealogyNode(nil), g.Nodes...)
	for index := range clone.Nodes {
		clone.Nodes[index].Lot = clone.Nodes[index].Lot.Clone()
		clone.Nodes[index].Parents = append([]string(nil), clone.Nodes[index].Parents...)
		clone.Nodes[index].Children = append([]string(nil), clone.Nodes[index].Children...)
		sort.Strings(clone.Nodes[index].Parents)
		sort.Strings(clone.Nodes[index].Children)
	}
	sort.Slice(clone.Nodes, func(i, j int) bool {
		if clone.Nodes[i].Depth != clone.Nodes[j].Depth {
			return clone.Nodes[i].Depth < clone.Nodes[j].Depth
		}
		return clone.Nodes[i].Lot.Code < clone.Nodes[j].Lot.Code
	})
	return clone
}

type MassBalance struct{ InputMicrounits, OutputMicrounits, LossMicrounits, ToleranceMicrounits int64 }

func (m MassBalance) Validate() error {
	if m.InputMicrounits <= 0 {
		return fmt.Errorf("%w: input mass must be positive", ErrInvalid)
	}
	if m.OutputMicrounits < 0 || m.LossMicrounits < 0 || m.ToleranceMicrounits < 0 {
		return fmt.Errorf("%w: mass fields cannot be negative", ErrInvalid)
	}
	delta := m.InputMicrounits - m.OutputMicrounits - m.LossMicrounits
	if delta < 0 {
		delta = -delta
	}
	if delta > m.ToleranceMicrounits {
		return fmt.Errorf("%w: mass balance delta %d exceeds tolerance %d", ErrConflict, delta, m.ToleranceMicrounits)
	}
	return nil
}
