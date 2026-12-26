package eino

import (
	"fmt"

	"zbot/shard/engine/store"
	"zbot/zh/domain"
)

func nativeWardIdentity(history store.NativeSourceHistory) (domain.WardSourceIdentity, error) {
	var expected domain.WardSourceIdentity
	set := false
	check := func(identity domain.WardSourceIdentity) error {
		if !set {
			expected, set = identity, true
			return nil
		}
		if expected.Ward != identity.Ward || expected.Token != identity.Token || expected.Policy != identity.Policy {
			return fmt.Errorf("native source history spans different ward identities")
		}
		return nil
	}
	for _, ref := range history.Roots {
		if err := check(ref.Ward); err != nil {
			return domain.WardSourceIdentity{}, err
		}
	}
	for _, item := range history.Children {
		if err := check(item.Reference.Ward); err != nil {
			return domain.WardSourceIdentity{}, err
		}
	}
	for _, ref := range history.WardReads {
		if ref.Failed {
			continue
		}
		if err := check(ref.Ward); err != nil {
			return domain.WardSourceIdentity{}, err
		}
	}
	if !set {
		return domain.WardSourceIdentity{}, fmt.Errorf("native source ward identity unavailable")
	}
	return expected, nil
}
