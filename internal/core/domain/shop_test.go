package shop

import "testing"

func TestNormalize(t *testing.T) {
	a, fa, err := Normalize([]Item{{"b", 1}, {"a", 2}, {"b", 2}})
	if err != nil || len(a) != 2 || a[0].ProductID != "a" || a[1].Quantity != 3 {
		t.Fatalf("%v %v", a, err)
	}
	_, fb, err := Normalize([]Item{{"b", 3}, {"a", 2}})
	if err != nil || fa != fb {
		t.Fatal("hash not canonical")
	}
	if _, _, err = Normalize([]Item{{"a", 0}}); err == nil {
		t.Fatal("accepted invalid quantity")
	}
}
