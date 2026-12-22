package usage

type Totals struct {
	MM        float64 `json:"mm"`
	Grams     float64 `json:"grams"`
	UnknownMM float64 `json:"unknown_mm,omitempty"`
}

func (t Totals) Add(other Totals) Totals {
	return Totals{t.MM + other.MM, t.Grams + other.Grams, t.UnknownMM + other.UnknownMM}
}

func (t Totals) Nonnegative() bool {
	return t.MM >= 0 && t.Grams >= 0 && t.UnknownMM >= 0
}

type Day struct {
	Total     Totals            `json:"total"`
	Materials map[string]Totals `json:"materials,omitempty"`
	Colors    map[string]Totals `json:"colors,omitempty"`
}

func (d Day) Add(other Day) Day {
	d.Total = d.Total.Add(other.Total)
	if len(other.Materials) > 0 && d.Materials == nil {
		d.Materials = make(map[string]Totals, len(other.Materials))
	}
	if len(other.Colors) > 0 && d.Colors == nil {
		d.Colors = make(map[string]Totals, len(other.Colors))
	}
	for key, value := range other.Materials {
		AddCategory(d.Materials, key, value)
	}
	for key, value := range other.Colors {
		AddCategory(d.Colors, key, value)
	}
	return d
}

func AddCategory(totals map[string]Totals, key string, usage Totals) {
	totals[key] = totals[key].Add(usage)
}
