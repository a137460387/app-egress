package tray

import "testing"

func TestSingleInstance(t *testing.T) {
	ok, err := acquireSingleInstance()
	if err != nil || !ok {
		t.Fatalf("first ok=%v err=%v", ok, err)
	}
	ok2, err := acquireSingleInstance()
	if err != nil {
		t.Fatal(err)
	}
	if ok2 {
		t.Fatal("second acquire must fail while first held")
	}
}
