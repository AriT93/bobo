package js

// SetSecure changes Secure after classes may have been used: their members of
// secure contexts only come and go. Classes that are themselves of secure
// contexts only are not handled.
func (rl *Realm) SetSecure(on bool) error {
	if rl.Secure == on {
		return nil
	}
	rl.Secure = on
	ctx := rl.use()
	for class, info := range rl.classes {
		for _, m := range class.Members {
			if !m.Secure || !rl.exposed(m.Exposed, false) || m.Unforgeable {
				continue
			}
			target := info.proto
			switch {
			case m.Static:
				target = info.ctor
			case class.Global:
				target = rl.global
			}
			var err error
			if on {
				err = rl.defineMember(ctx, target, m)
			} else {
				var key any = m.Name
				if m.Symbol != 0 {
					key = m.Symbol
				}
				_, err = rl.Delete(rl.r.own(rl.r.dup(target)), key)
			}
			if err != nil {
				return err
			}
		}
	}
	return nil
}
