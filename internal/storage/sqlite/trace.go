package sqlite

import (
	"context"
	"fmt"
	"time"

	"github.com/11DingKing/shanxi-new-metals-operations/internal/domain"
	"github.com/11DingKing/shanxi-new-metals-operations/internal/repository"
)

func (s *Store) Genealogy(ctx context.Context, tx repository.Tx, rootID string, maxDepth int) (domain.Genealogy, error) {
	if maxDepth < 1 || maxDepth > 32 {
		return domain.Genealogy{}, fmt.Errorf("%w: depth must be between 1 and 32", domain.ErrInvalid)
	}
	query := `WITH RECURSIVE chain(lot_id,run_id,depth,input_quantity,path) AS (
SELECT ?,lo.run_id,0,lo.quantity_microunits,','||?||',' FROM lot_outputs lo WHERE lo.lot_id=?
UNION ALL SELECT li.lot_id,lo.run_id,chain.depth+1,li.quantity_microunits,chain.path||li.lot_id||',' FROM chain JOIN lot_inputs li ON li.run_id=chain.run_id LEFT JOIN lot_outputs lo ON lo.lot_id=li.lot_id WHERE chain.depth<? AND instr(chain.path,','||li.lot_id||',')=0)
SELECT DISTINCT lot_id,COALESCE(run_id,''),depth,input_quantity FROM chain ORDER BY depth,lot_id`
	rows, err := execer(s, tx).QueryContext(ctx, query, rootID, rootID, rootID, maxDepth)
	if err != nil {
		return domain.Genealogy{}, fmt.Errorf("query genealogy: %w", err)
	}
	defer rows.Close()
	result := domain.Genealogy{RootLotID: rootID, GeneratedAt: time.Now().UTC()}
	for rows.Next() {
		var lotID, runID string
		var depth int
		var quantity int64
		if err := rows.Scan(&lotID, &runID, &depth, &quantity); err != nil {
			return domain.Genealogy{}, err
		}
		lot, err := s.GetLot(ctx, tx, lotID)
		if err != nil {
			return domain.Genealogy{}, err
		}
		result.Nodes = append(result.Nodes, domain.GenealogyNode{Lot: lot, ProducedByRunID: runID, Depth: depth, InputQuantityMicrounits: quantity})
	}
	if err := rows.Err(); err != nil {
		return domain.Genealogy{}, err
	}
	if len(result.Nodes) == 0 {
		lot, err := s.GetLot(ctx, tx, rootID)
		if err != nil {
			return domain.Genealogy{}, err
		}
		result.Nodes = []domain.GenealogyNode{{Lot: lot, Depth: 0}}
	}
	return result.Ordered(), result.Validate()
}
