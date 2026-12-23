// Package metrics defines count formats shared by platform modules.
package metrics

import (
	"fmt"
	"math/big"
	"regexp"
	"strings"
)

// MaxCount is the largest integer preserved by both JSON and JavaScript numbers.
const MaxCount int64 = 1<<53 - 1

var countPattern = regexp.MustCompile(`^(0|[1-9][0-9]*|[1-9][0-9]{0,2}(,[0-9]{3})+)(\.[0-9]+)?(万|亿|[wW])?$`)

type Count struct {
	Value       int64
	Raw         string
	Approximate bool
}

// ParseCount parses only the displayed count. A unit suffix always denotes
// reduced display precision, even when its scaled value happens to be integral.
func ParseCount(raw string) (Count, error) {
	value := strings.TrimSpace(raw)
	if len(value) > 128 || !countPattern.MatchString(value) {
		return Count{}, fmt.Errorf("无法解析页面计数 %q", bounded(value))
	}
	result := Count{Raw: value}
	multiplier := int64(1)
	for _, unit := range []struct {
		suffix string
		scale  int64
	}{{"万", 10_000}, {"亿", 100_000_000}, {"w", 10_000}, {"W", 10_000}} {
		if strings.HasSuffix(value, unit.suffix) {
			result.Approximate = true
			multiplier = unit.scale
			value = strings.TrimSuffix(value, unit.suffix)
			break
		}
	}
	if strings.Contains(value, ".") && !result.Approximate {
		return Count{}, fmt.Errorf("无单位的计数必须为整数")
	}
	number, ok := new(big.Rat).SetString(strings.ReplaceAll(value, ",", ""))
	if !ok {
		return Count{}, fmt.Errorf("页面计数无效")
	}
	number.Mul(number, new(big.Rat).SetInt64(multiplier))
	if !number.IsInt() || !number.Num().IsInt64() || number.Sign() < 0 || number.Num().Int64() > MaxCount {
		return Count{}, fmt.Errorf("页面计数不在可安全表示的非负整数范围内")
	}
	result.Value = number.Num().Int64()
	return result, nil
}

func bounded(value string) string {
	if len([]rune(value)) > 40 {
		return string([]rune(value)[:40]) + "…"
	}
	return value
}

func (c Count) AddTo(result map[string]any, key string) {
	result[key+"_count"] = c.Value
	result[key+"_raw"] = c.Raw
	result[key+"_approximate"] = c.Approximate
}
