// DO NOT MODIFY — grading tests for the converter package.
package converter

import (
	"errors"
	"math"
	"strings"
	"testing"
)

const epsilon = 1e-9

func almostEqual(a, b float64) bool { return math.Abs(a-b) < epsilon }

func TestUnitConstants(t *testing.T) {
	if Celsius != "C" || Fahrenheit != "F" || Kelvin != "K" {
		t.Fatalf("unit constants must be C, F, K; got %q %q %q", Celsius, Fahrenheit, Kelvin)
	}
}

func TestParseUnit(t *testing.T) {
	tests := []struct {
		in   string
		want Unit
	}{
		{"C", Celsius}, {"c", Celsius}, {" c ", Celsius},
		{"F", Fahrenheit}, {"f", Fahrenheit},
		{"K", Kelvin}, {"k", Kelvin}, {"\tK\n", Kelvin},
	}
	for _, tc := range tests {
		t.Run(tc.in, func(t *testing.T) {
			got, err := ParseUnit(tc.in)
			if err != nil {
				t.Fatalf("ParseUnit(%q) unexpected error: %v", tc.in, err)
			}
			if got != tc.want {
				t.Errorf("ParseUnit(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestParseUnitInvalid(t *testing.T) {
	for _, in := range []string{"", "X", "celsius", "CF", "°C"} {
		t.Run(in, func(t *testing.T) {
			_, err := ParseUnit(in)
			if err == nil {
				t.Fatalf("ParseUnit(%q) expected error, got nil", in)
			}
			if !errors.Is(err, ErrUnknownUnit) {
				t.Errorf("ParseUnit(%q) error must wrap ErrUnknownUnit (use %%w); got %v", in, err)
			}
			if in != "" && !strings.Contains(err.Error(), in) {
				t.Errorf("ParseUnit(%q) error message must include the bad input; got %q", in, err.Error())
			}
		})
	}
}

func TestConvert(t *testing.T) {
	tests := []struct {
		name     string
		value    float64
		from, to Unit
		want     float64
	}{
		{"C to F boiling", 100, Celsius, Fahrenheit, 212},
		{"C to F freezing", 0, Celsius, Fahrenheit, 32},
		{"C to F -40 crossover", -40, Celsius, Fahrenheit, -40},
		{"F to C", 212, Fahrenheit, Celsius, 100},
		{"C to K", 0, Celsius, Kelvin, 273.15},
		{"K to C", 0, Kelvin, Celsius, -273.15},
		{"F to K", 32, Fahrenheit, Kelvin, 273.15},
		{"K to F", 373.15, Kelvin, Fahrenheit, 212},
		{"same unit C", 21.5, Celsius, Celsius, 21.5},
		{"same unit K", 10, Kelvin, Kelvin, 10},
		{"exactly absolute zero C", -273.15, Celsius, Kelvin, 0},
		{"exactly absolute zero F", -459.67, Fahrenheit, Kelvin, 0},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := Convert(tc.value, tc.from, tc.to)
			if err != nil {
				t.Fatalf("Convert(%v, %s, %s) unexpected error: %v", tc.value, tc.from, tc.to, err)
			}
			if math.Abs(got-tc.want) > 1e-6 {
				t.Errorf("Convert(%v, %s, %s) = %v, want %v", tc.value, tc.from, tc.to, got, tc.want)
			}
		})
	}
}

func TestConvertBelowAbsoluteZero(t *testing.T) {
	tests := []struct {
		value float64
		unit  Unit
	}{
		{-273.16, Celsius},
		{-300, Celsius},
		{-460, Fahrenheit},
		{-0.01, Kelvin},
	}
	for _, tc := range tests {
		t.Run(string(tc.unit), func(t *testing.T) {
			_, err := Convert(tc.value, tc.unit, Celsius)
			if err == nil {
				t.Fatalf("Convert(%v, %s, C) expected error, got nil", tc.value, tc.unit)
			}
			if !errors.Is(err, ErrBelowAbsoluteZero) {
				t.Errorf("error must satisfy errors.Is(err, ErrBelowAbsoluteZero); got %v", err)
			}
			var ce *ConversionError
			if !errors.As(err, &ce) {
				t.Fatalf("error must be (or wrap) a *ConversionError; got %T", err)
			}
			if !almostEqual(ce.Value, tc.value) || ce.Unit != tc.unit {
				t.Errorf("ConversionError fields = {Value:%v Unit:%q}, want {Value:%v Unit:%q}",
					ce.Value, ce.Unit, tc.value, tc.unit)
			}
			msg := err.Error()
			if !strings.Contains(msg, string(tc.unit)) || !strings.Contains(msg, ErrBelowAbsoluteZero.Error()) {
				t.Errorf("error message should mention the unit and the cause; got %q", msg)
			}
		})
	}
}

func TestConvertUnknownUnit(t *testing.T) {
	if _, err := Convert(10, Unit("X"), Celsius); !errors.Is(err, ErrUnknownUnit) {
		t.Errorf("invalid 'from' unit: want ErrUnknownUnit, got %v", err)
	}
	if _, err := Convert(10, Celsius, Unit("X")); !errors.Is(err, ErrUnknownUnit) {
		t.Errorf("invalid 'to' unit: want ErrUnknownUnit, got %v", err)
	}
}

func TestConversionErrorUnwrap(t *testing.T) {
	ce := &ConversionError{Value: 1, Unit: Celsius, Err: ErrBelowAbsoluteZero}
	if ce.Unwrap() != ErrBelowAbsoluteZero {
		t.Errorf("Unwrap() must return the Err field")
	}
}
