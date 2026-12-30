package proxy

import "testing"

func pbVarint(v uint64) []byte {
	var b []byte
	for v >= 0x80 {
		b = append(b, byte(v)|0x80)
		v >>= 7
	}
	return append(b, byte(v))
}

func pbStr(num int, s string) []byte {
	b := pbVarint(uint64(num)<<3 | 2)
	b = append(b, pbVarint(uint64(len(s)))...)
	return append(b, s...)
}

func pbMsg(num int, inner []byte) []byte {
	b := pbVarint(uint64(num)<<3 | 2)
	b = append(b, pbVarint(uint64(len(inner)))...)
	return append(b, inner...)
}

func TestExtractMappedMethods(t *testing.T) {
	cases := []struct {
		name, method, kind, target string
		msg                        []byte
	}{
		{"machine get", MethodMachineGet, "machine", "mch_a", pbStr(1, "mch_a")},
		{"machine remove", MethodMachineRemove, "machine", "mch_a", pbStr(1, "mch_a")},
		{"disk copy", MethodDiskCopy, "disk", "dsk_a", pbStr(1, "dsk_a")},
		{"secret get", MethodSecretGet, "secret", "prod/db", pbMsg(1, append(pbStr(1, "prod"), pbStr(2, "db")...))},
		{"exec first frame", MethodInsideExec, "machine", "mch_a", pbMsg(1, pbStr(1, "mch_a"))},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			kind, target, ok, err := Extract(tc.method, tc.msg)
			if err != nil || !ok || kind != tc.kind || target != tc.target {
				t.Fatalf("got %q %q %v %v", kind, target, ok, err)
			}
		})
	}
}

func TestExtractRejectsMalformedAndUnmapped(t *testing.T) {
	if _, _, ok, err := Extract("/other.Service/Call", pbStr(1, "x")); ok || err != nil {
		t.Fatalf("unmapped: ok=%v err=%v", ok, err)
	}
	for _, method := range []string{MethodMachineGet, MethodDiskCopy, MethodSecretGet, MethodInsideExec} {
		if _, _, _, err := Extract(method, []byte{0x0a, 0xff}); err == nil {
			t.Fatalf("%s accepted truncated message", method)
		}
	}
}

func TestPolicyObjectScope(t *testing.T) {
	p := FromClaims(claimsForTest(MethodMachineGet, MethodInsideExec, MethodDiskCopy, MethodSecretGet))
	if d := p.Check(MethodMachineGet, pbStr(1, "mch_a")); !d.Allowed {
		t.Fatalf("machine a denied: %+v", d)
	}
	if d := p.Check(MethodMachineGet, pbStr(1, "mch_b")); d.Allowed || d.Reason != "object_not_allowed" {
		t.Fatalf("machine b: %+v", d)
	}
	if d := p.Check(MethodDiskCopy, pbStr(1, "dsk_a")); d.Allowed || d.Reason != "object_not_allowed" {
		t.Fatalf("disk copy: %+v", d)
	}
	if d := p.Check(MethodSecretGet, pbMsg(1, append(pbStr(1, "prod"), pbStr(2, "db")...))); d.Allowed {
		t.Fatalf("secret get: %+v", d)
	}
	if d := p.Check("/unknown.Service/Method", nil); d.Allowed || d.Reason != "method_not_allowed" {
		t.Fatalf("unknown method: %+v", d)
	}
}
