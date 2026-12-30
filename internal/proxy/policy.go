package proxy

import (
	"vxkey/internal/token"
)

// Decision is the outcome of checking one request frame.
type Decision struct {
	Allowed bool
	Kind    string
	Target  string
	Reason  string
}

type Policy struct {
	methods map[string]struct{}
	objects map[string]map[string]struct{}
}

// FromClaims compiles a token into a deny-by-default policy.
func FromClaims(c token.Claims) *Policy {
	p := &Policy{
		methods: make(map[string]struct{}, len(c.Methods)),
		objects: make(map[string]map[string]struct{}, len(c.Objects)),
	}
	for _, m := range c.Methods {
		p.methods[m] = struct{}{}
	}
	for kind, ids := range c.Objects {
		set := make(map[string]struct{}, len(ids))
		for _, id := range ids {
			set[id] = struct{}{}
		}
		p.objects[kind] = set
	}
	return p
}

// AllowsMethod reports whether the token names this method at all.
func (p *Policy) AllowsMethod(method string) bool {
	_, ok := p.methods[method]
	return ok
}

// Check inspects the first request message and applies method and object rules.
func (p *Policy) Check(method string, first []byte) Decision {
	if !p.AllowsMethod(method) {
		return Decision{Reason: "method_not_allowed"}
	}
	kind, target, mapped, err := Extract(method, first)
	if err != nil {
		return Decision{Reason: "malformed_request"}
	}
	if !mapped {
		return Decision{Allowed: true, Target: "-", Reason: "allowed"}
	}
	allowed, ok := p.objects[kind]
	if !ok || len(allowed) == 0 {
		return Decision{Kind: kind, Target: target, Reason: "object_not_allowed"}
	}
	if _, ok := allowed[target]; !ok {
		return Decision{Kind: kind, Target: target, Reason: "object_not_allowed"}
	}
	return Decision{Allowed: true, Kind: kind, Target: target, Reason: "allowed"}
}
