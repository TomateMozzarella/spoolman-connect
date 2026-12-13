package main

import "testing"

func TestUsageDayAggregationWithMissingCategories(t *testing.T) {
	first := usageDay{Total: usageTotals{MM: 10, UnknownMM: 10}}
	second := usageDay{Total: usageTotals{MM: 20, Grams: 2},
		Materials: map[string]usageTotals{"PLA": {MM: 20, Grams: 2}},
		Colors:    map[string]usageTotals{"aabbcc": {MM: 20, Grams: 2}},
	}
	var sum usageDay
	sum = sum.plus(first).plus(second).plus(second)
	if sum.Total.MM != 50 || sum.Materials["PLA"].Grams != 4 ||
		sum.Colors["aabbcc"].Grams != 4 || second.Materials["PLA"].Grams != 2 {
		t.Fatalf("incorrect aggregate: %+v; source: %+v", sum, second)
	}
}
