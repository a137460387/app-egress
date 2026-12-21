package tray

import "testing"

func TestSingleInstance(t *testing.T) {
	ok, err := acquireSingleInstance()
	if err != nil {
		t.Fatalf("first acquire: %v", err)
	}
	if !ok {
		// live tray 驻留: 互斥体由外部进程持有, 二次获取仍应失败
		ok2, err := acquireSingleInstance()
		if err != nil {
			t.Fatal(err)
		}
		if ok2 {
			t.Fatal("second acquire unexpectedly succeeded while external tray holds mutex")
		}
		t.Skip("external tray holds mutex")
	}
	ok2, err := acquireSingleInstance()
	if err != nil {
		t.Fatal(err)
	}
	if ok2 {
		t.Fatal("second acquire must fail while first held")
	}
}
