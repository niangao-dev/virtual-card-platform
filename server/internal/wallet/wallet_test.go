package wallet

import "testing"

// 公开的测试助记词，地址是 Hardhat 的 0 号和 1 号账户。
func TestKnownAddresses(t *testing.T) {
	xpub, err := XPub("test test test test test test test test test test test junk")
	if err != nil {
		t.Fatal(err)
	}
	d, err := New(xpub)
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range []string{"0xf39Fd6e51aad88F6F4ce6aB8827279cffFb92266", "0x70997970C51812dc3A010C7d01b50e0d17dc79C8"} {
		if got, err := d.Address(uint32(i)); err != nil || got != want {
			t.Errorf("地址 %d = %s（%v），期望 %s", i, got, err, want)
		}
	}
}
