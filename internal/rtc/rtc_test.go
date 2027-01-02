package rtc

import "testing"

func TestTransaction(t *testing.T) {
	var ms int64
	d := Device{Clock: &Manual{Millis: func() int64 { return ms }}}
	write := func(s string, want byte) {
		t.Helper()
		d.Out(0xff0a, Begin)
		for _, c := range []byte(s) {
			d.Out(0x330b, c)
		}
		d.Out(Control, Commit)
		if got := d.In(Control); got != want {
			t.Fatalf("%q status %d want %d", s, got, want)
		}
	}
	read := func(want string) {
		t.Helper()
		d.Out(Control, Snapshot)
		if d.In(Control) != OK {
			t.Fatal("snapshot")
		}
		ms += 1000 // advance between latching and first byte
		for _, c := range []byte(want) {
			if got := d.In(0xab0b); got != c {
				t.Fatalf("%s: got %q want %q", want, got, c)
			}
		}
		if d.In(Data) != 0 {
			t.Fatal("snapshot did not end")
		}
	}
	d.Out(Control, Snapshot)
	if d.In(Control) != Unset {
		t.Fatal("not unset")
	}
	write("0001-01-01 00:00:00", OK)
	read("0001-01-01 00:00:00")
	write("2000-02-28 23:59:59", OK)
	for _, bad := range []string{"", "2000-01-01 00:00:000", "0000-01-01 00:00:00", "1900-02-29 00:00:00", "2027-02-29 00:00:00", "2027-04-31 00:00:00", "2027-13-01 00:00:00", "2027-01-01 24:00:00", "2027-01-01 00:60:00", "2027-01-01 00:00:60", "2027/01/01 00:00:00", "2027-01-01  1:00:00"} {
		write(bad, Invalid)
	}
	read("2000-02-28 23:59:59")
	read("2000-02-29 00:00:00")
	write("2099-12-31 23:59:59", OK)
	ms += 1000
	read("2100-01-01 00:00:00")
	write("9999-12-31 23:59:59", OK)
	ms += 1000
	d.Out(Control, Snapshot)
	if d.In(Control) != Fault {
		t.Fatal("year overflow")
	}
	d.Clock = Host{}
	write("2027-01-01 21:30:00", ReadOnly)
}
