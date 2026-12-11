package server

import "testing"

func TestCheckListenAddr(t *testing.T) {
	for _, a := range []string{"127.0.0.1:7317", "localhost:7317", "192.168.50.16:7317", "10.0.0.2:1", "100.101.102.103:7317", "[::1]:7317"} {
		if err := CheckListenAddr(a); err != nil {
			t.Errorf("%s refused: %v", a, err)
		}
	}
	for _, a := range []string{"0.0.0.0:7317", "[::]:7317", "8.8.8.8:7317", "example.com:7317", ":7317"} {
		if err := CheckListenAddr(a); err == nil {
			t.Errorf("%s accepted", a)
		}
	}
}
