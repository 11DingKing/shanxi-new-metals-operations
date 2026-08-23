package domain_test

import (
	"errors"
	"testing"
	"time"

	"github.com/11DingKing/shanxi-new-metals-operations/internal/domain"
)

func TestGenealogyValidationOrderingAndClone(t *testing.T) {
	now := time.Now().UTC()
	lot, _ := domain.NewMaterialLot("lot", "f", "LOT", "magnesium", 1, now)
	genealogy := domain.Genealogy{RootLotID: "lot", GeneratedAt: now, Nodes: []domain.GenealogyNode{{Lot: lot, Depth: 0, Parents: []string{"b", "a"}, Children: []string{"d", "c"}}}}
	if err := genealogy.Validate(); err != nil {
		t.Fatal(err)
	}
	ordered := genealogy.Ordered()
	if ordered.Nodes[0].Parents[0] != "a" || ordered.Nodes[0].Children[0] != "c" {
		t.Fatal("genealogy was not ordered")
	}
	ordered.Nodes[0].Parents[0] = "changed"
	if genealogy.Nodes[0].Parents[0] != "b" {
		t.Fatal("genealogy clone shares parents")
	}
	genealogy.Nodes = append(genealogy.Nodes, genealogy.Nodes[0])
	if !errors.Is(genealogy.Validate(), domain.ErrConflict) {
		t.Fatal("duplicate node accepted")
	}
}

func TestMassBalanceBoundaries(t *testing.T) {
	cases := []struct {
		name    string
		balance domain.MassBalance
		valid   bool
	}{{"exact", domain.MassBalance{InputMicrounits: 100, OutputMicrounits: 90, LossMicrounits: 10}, true}, {"tolerance", domain.MassBalance{InputMicrounits: 100, OutputMicrounits: 90, LossMicrounits: 9, ToleranceMicrounits: 1}, true}, {"over", domain.MassBalance{InputMicrounits: 100, OutputMicrounits: 90, LossMicrounits: 8, ToleranceMicrounits: 1}, false}, {"negative", domain.MassBalance{InputMicrounits: -1}, false}}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			err := test.balance.Validate()
			if test.valid && err != nil {
				t.Fatal(err)
			}
			if !test.valid && !errors.Is(err, domain.ErrInvalid) && !errors.Is(err, domain.ErrConflict) {
				t.Fatalf("err=%v", err)
			}
		})
	}
}
