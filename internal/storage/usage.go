package storage

import (
	"context"
	"encoding/json"

	"github.com/prusa3d/prusa-connect/sdk/wirerpc"
	"github.com/tomatemozzarella/spoolman-connect/internal/usage"
)

// The JSON representation remains the portable backup format. The relational
// totals and category rows let dashboard statistics aggregate without decoding it.
func (w *Write) saveUsageJSON(key, day, body string) error {
	var value usage.Day
	if err := json.Unmarshal([]byte(body), &value); err != nil {
		return err
	}
	_, err := w.tx.ExecContext(w.ctx, `INSERT INTO spoolman_usage_days(position,day,body,mm,grams,unknown_mm)
	VALUES($1,$2,$3,$4,$5,$6) ON CONFLICT(position,day) DO UPDATE SET body=excluded.body,mm=excluded.mm,grams=excluded.grams,unknown_mm=excluded.unknown_mm`,
		key, day, body, value.Total.MM, value.Total.Grams, value.Total.UnknownMM)
	if err != nil {
		return err
	}
	if _, err := w.tx.ExecContext(w.ctx, "DELETE FROM spoolman_usage_categories WHERE position=$1 AND day=$2", key, day); err != nil {
		return err
	}
	for kind, items := range map[string]map[string]usage.Totals{"materials": value.Materials, "colors": value.Colors} {
		for name, t := range items {
			if _, err := w.tx.ExecContext(w.ctx, `INSERT INTO spoolman_usage_categories(position,day,kind,name,mm,grams,unknown_mm)
			VALUES($1,$2,$3,$4,$5,$6,$7)`, key, day, kind, name, t.MM, t.Grams, t.UnknownMM); err != nil {
				return err
			}
		}
	}
	return nil
}

// UsageTotals aggregates within caller-authorized position keys and the active generation.
func (s *Store) UsageTotals(ctx context.Context, keys []string, generation int64, cutoff string) (map[string]usage.Day, error) {
	groups := make(map[string]string, len(keys))
	for _, key := range keys {
		groups[key] = ""
	}
	result, err := s.UsageByGroup(ctx, groups, generation, cutoff)
	if result[""] == nil {
		result[""] = make(map[string]usage.Day)
	}
	return result[""], err
}

// UsageByGroup aggregates every authorized position in one consistent snapshot.
// Keys are position IDs and values are printer groups assigned by the caller.
func (s *Store) UsageByGroup(ctx context.Context, groups map[string]string, generation int64, cutoff string) (map[string]map[string]usage.Day, error) {
	result := make(map[string]map[string]usage.Day)
	if len(groups) == 0 {
		return result, nil
	}
	encoded, err := json.Marshal(groups)
	if err != nil {
		return result, err
	}
	// A single JSON parameter avoids SQLite and PostgreSQL parameter count limits.
	authorized := "json_each($3)"
	if s.engine == wirerpc.DatabasePostgres {
		authorized = "jsonb_each_text($3::jsonb)"
	}
	query := `WITH selected AS (
	SELECT p.key,a.value AS printer FROM spoolman_positions p JOIN ` + authorized + ` a ON a.key=p.key WHERE p.stats_generation=$1
	)
	SELECT s.printer,d.day,'total','',SUM(d.mm),SUM(d.grams),SUM(d.unknown_mm)
	FROM spoolman_usage_days d JOIN selected s ON s.key=d.position WHERE d.day >= $2 GROUP BY s.printer,d.day
	UNION ALL
	SELECT s.printer,c.day,c.kind,c.name,SUM(c.mm),SUM(c.grams),SUM(c.unknown_mm)
	FROM spoolman_usage_categories c JOIN selected s ON s.key=c.position WHERE c.day >= $2 GROUP BY s.printer,c.day,c.kind,c.name`
	err = s.Snapshot(ctx, func(snapshot *Snapshot) error {
		rows, err := snapshot.tx.QueryContext(snapshot.ctx, query, generation, cutoff, string(encoded))
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var printer, date, kind, name string
			var total usage.Totals
			if err := rows.Scan(&printer, &date, &kind, &name, &total.MM, &total.Grams, &total.UnknownMM); err != nil {
				return err
			}
			if result[printer] == nil {
				result[printer] = make(map[string]usage.Day)
			}
			day := result[printer][date]
			switch kind {
			case "total":
				day.Total = total
			case "materials":
				if day.Materials == nil {
					day.Materials = map[string]usage.Totals{}
				}
				day.Materials[name] = total
			case "colors":
				if day.Colors == nil {
					day.Colors = map[string]usage.Totals{}
				}
				day.Colors[name] = total
			}
			result[printer][date] = day
		}
		return rows.Err()
	})
	return result, err
}
