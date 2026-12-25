package keadhcp4

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
)

type rawObject = map[string]json.RawMessage

// mergeSubnet keeps the settings Subnet does not model.
func mergeSubnet(current json.RawMessage, want Subnet) (json.RawMessage, error) {
	var old struct {
		Pools      []json.RawMessage `json:"pools"`
		OptionData []json.RawMessage `json:"option-data"`
	}
	if err := json.Unmarshal(current, &old); err != nil {
		return nil, err
	}

	merged, err := mergeObject(current, want)
	if err != nil {
		return nil, err
	}
	if err := setOptionData(merged, old.OptionData, want.OptionData); err != nil {
		return nil, err
	}

	if len(want.Pools) > 0 {
		pools, err := mergePools(old.Pools, want.Pools)
		if err != nil {
			return nil, err
		}
		if merged["pools"], err = json.Marshal(pools); err != nil {
			return nil, err
		}
	}

	return json.Marshal(merged)
}

func mergePools(current []json.RawMessage, want []Pool) ([]rawObject, error) {
	old := make([]Pool, len(current))
	for i := range current {
		if err := json.Unmarshal(current[i], &old[i]); err != nil {
			return nil, err
		}
	}

	merged := make([]rawObject, len(want))
	for i, j := range matchPools(old, want) {
		var pool json.RawMessage
		var options struct {
			OptionData []json.RawMessage `json:"option-data"`
		}
		if j >= 0 {
			pool = current[j]
			if err := json.Unmarshal(pool, &options); err != nil {
				return nil, err
			}
		}

		var err error
		if merged[i], err = mergeObject(pool, want[i]); err != nil {
			return nil, err
		}
		if err := setOptionData(merged[i], options.OptionData, want[i].OptionData); err != nil {
			return nil, err
		}
	}
	return merged, nil
}

// matchPools matches by range, then by overlap.
func matchPools(old, want []Pool) []int {
	return match(old, want,
		func(a, b Pool) bool {
			aFirst, aLast, aErr := ParsePool(a.Pool)
			bFirst, bLast, bErr := ParsePool(b.Pool)
			return aErr == nil && bErr == nil && aFirst == bFirst && aLast == bLast
		},
		func(a, b Pool) bool {
			aFirst, aLast, aErr := ParsePool(a.Pool)
			bFirst, bLast, bErr := ParsePool(b.Pool)
			return aErr == nil && bErr == nil && !aLast.Less(bFirst) && !bLast.Less(aFirst)
		},
	)
}

func setOptionData(object rawObject, current []json.RawMessage, want []OptionData) error {
	if len(want) == 0 {
		return nil
	}

	old := make([]OptionData, len(current))
	for i := range current {
		if err := json.Unmarshal(current[i], &old[i]); err != nil {
			return err
		}
	}

	merged := make([]rawObject, len(want))
	for i, j := range matchOptionData(old, want) {
		var option json.RawMessage
		if j >= 0 {
			option = current[j]
		}
		var err error
		if merged[i], err = mergeObject(option, want[i]); err != nil {
			return err
		}
	}

	var err error
	object["option-data"], err = json.Marshal(merged)
	return err
}

// matchOptionData prefers options with equal classes.
func matchOptionData(old, want []OptionData) []int {
	sameOption := func(a, b OptionData) bool {
		if a.Space != nil && b.Space != nil && *a.Space != *b.Space {
			return false
		}
		if a.Code != nil && b.Code != nil {
			return *a.Code == *b.Code
		}
		return a.Name != nil && b.Name != nil && *a.Name == *b.Name
	}
	sorted := func(s []string) []string {
		return slices.Sorted(slices.Values(s))
	}
	return match(old, want,
		func(a, b OptionData) bool {
			return sameOption(a, b) && slices.Equal(sorted(a.ClientClasses), sorted(b.ClientClasses))
		},
		sameOption,
	)
}

// match returns the index in old of each want, or -1.
func match[T any](old, want []T, criteria ...func(old, want T) bool) []int {
	index := make([]int, len(want))
	for i := range index {
		index[i] = -1
	}
	used := make([]bool, len(old))
	for _, same := range criteria {
		for i := range want {
			for j := range old {
				if index[i] < 0 && !used[j] && same(old[j], want[i]) {
					index[i], used[j] = j, true
				}
			}
		}
	}
	return index
}

func mergeObject(current json.RawMessage, want any) (rawObject, error) {
	merged := rawObject{}
	if current != nil {
		if err := json.Unmarshal(current, &merged); err != nil {
			return nil, err
		}
	}
	for _, field := range jsonFields(reflect.TypeOf(want)) {
		delete(merged, field)
	}

	encoded, err := json.Marshal(want)
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(encoded, &merged); err != nil {
		return nil, err
	}
	return merged, nil
}

func jsonFields(t reflect.Type) []string {
	var fields []string
	for field := range t.Fields() {
		name, _, _ := strings.Cut(field.Tag.Get("json"), ",")
		if name != "" && name != "-" {
			fields = append(fields, name)
		}
	}
	if t == reflect.TypeFor[OptionData]() {
		fields = append(fields, jsonFields(reflect.TypeFor[optionDataWire]())...)
	}
	return fields
}
