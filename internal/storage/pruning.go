package storage

import (
	"context"
	"encoding/json"
	"github.com/tomatemozzarella/spoolman-connect/internal/position"
)

func (s *Store) KnownPrinters(ctx context.Context, scope string) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT DISTINCT device_id FROM spoolman_positions WHERE scope_id=$1 AND device_id<>''", scope)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		list = append(list, id)
	}
	return list, rows.Err()
}

// The caller confirmed this printer is permanently retired. Preserve pending
// and unassigned material; for settled records release the spool, honor the
// existing history/statistics retention, and delete an empty position.
func (s *Store) PruneRetired(ctx context.Context, scope, device string, historyCutoff *int64, statsCutoff string) (removed int, err error) {
	err = s.Update(ctx, func(w *Write) error {
		rows, err := w.tx.QueryContext(w.ctx, `SELECT p.key,p.body,p.tool_id FROM spoolman_positions p
			WHERE p.scope_id=$1 AND p.device_id=$2 AND p.pending_mm=0`, scope, device)
		if err != nil {
			return err
		}
		type retired struct {
			key, tool string
			a         position.Assignment
		}
		var settled []retired
		for rows.Next() {
			var item retired
			var body string
			if err := rows.Scan(&item.key, &body, &item.tool); err != nil {
				rows.Close()
				return err
			}
			if err := json.Unmarshal([]byte(body), &item.a); err != nil {
				rows.Close()
				return err
			}
			if item.a.Unassigned == 0 && len(item.a.Prints) == 0 && len(item.a.Measured) == 0 && item.a.PendingSpool == 0 {
				settled = append(settled, item)
			}
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return err
		}
		rows.Close()
		for _, item := range settled {
			if historyCutoff != nil {
				if _, err := w.tx.ExecContext(w.ctx, "DELETE FROM spoolman_history WHERE position=$1 AND at_epoch<$2", item.key, *historyCutoff); err != nil {
					return err
				}
			}
			if statsCutoff != "" {
				if _, err := w.tx.ExecContext(w.ctx, "DELETE FROM spoolman_usage_days WHERE position=$1 AND day<$2", item.key, statsCutoff); err != nil {
					return err
				}
			}
			var held bool
			if err := w.tx.QueryRowContext(w.ctx, `SELECT EXISTS(SELECT 1 FROM spoolman_history WHERE position=$1)
				OR EXISTS(SELECT 1 FROM spoolman_usage_days WHERE position=$1)`, item.key).Scan(&held); err != nil {
				return err
			}
			if !held {
				if _, err := w.tx.ExecContext(w.ctx, "DELETE FROM spoolman_positions WHERE key=$1", item.key); err != nil {
					return err
				}
				removed++
				continue
			}
			if item.a.SpoolID > 0 {
				item.a.SpoolID = 0
				item.a.Baseline = nil
				item.a.Version++
				item.a.Revision++
				raw, err := json.Marshal(item.a)
				if err != nil {
					return err
				}
				if err := w.SaveHead(item.key, Position{Body: string(raw), ScopeID: scope, DeviceID: device, ToolID: item.tool, Generation: item.a.StatsGeneration}); err != nil {
					return err
				}
			}
		}
		return nil
	})
	return removed, err
}
