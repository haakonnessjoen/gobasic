package interpreter

import (
	"fmt"
	"strconv"
)

type Value struct {
	NumVal float64
	StrVal string
	IsStr  bool
}

func NumValue(n float64) Value  { return Value{NumVal: n} }
func StrValue(s string) Value   { return Value{StrVal: s, IsStr: true} }

func (v Value) String() string {
	if v.IsStr {
		return v.StrVal
	}
	if v.NumVal == float64(int(v.NumVal)) {
		return strconv.Itoa(int(v.NumVal))
	}
	return strconv.FormatFloat(v.NumVal, 'f', -1, 64)
}

// PrintString formats a value for PRINT output.
// Numbers get a leading space (positive) or "-" (negative) and a trailing space.
func (v Value) PrintString() string {
	if v.IsStr {
		return v.StrVal
	}
	s := v.String()
	if v.NumVal < 0 {
		return s + " "
	}
	return " " + s + " "
}

func (v Value) AsNumber() (float64, error) {
	if v.IsStr {
		return 0, fmt.Errorf("type mismatch: expected number, got string")
	}
	return v.NumVal, nil
}

func (v Value) IsTruthy() bool {
	if v.IsStr {
		return v.StrVal != ""
	}
	return v.NumVal != 0
}
