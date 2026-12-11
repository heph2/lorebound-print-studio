package registration

import "testing"

func TestReferenceFileAllowlistAndIsolation(t *testing.T) {
	profiles := Catalog()
	ref := profiles[0]
	for _, name := range []string{"profile.json", "../reference.pdf", "reference.pdf/", "top-left.svg", "../" + ReferenceID + "/top-left.png"} {
		if _, err := ReadFile(ref.ID, name); err == nil {
			t.Fatal("nonallowlisted file exposed", name)
		}
	}
	if _, err := ReadFile("unknown", "reference.pdf"); err == nil {
		t.Fatal("unknown ID accepted")
	}
	profiles[0].Marks[0].File = "mutated"
	again, _ := Lookup(ref.ID)
	if again.Marks[0].File != "top-left.png" {
		t.Fatal("caller mutated embedded catalog")
	}
}
