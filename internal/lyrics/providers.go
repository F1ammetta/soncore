package lyrics

import "strings"

// ProvidersFromNames builds the external waterfall in the given order. Unknown
// names are ignored; the caller is expected to validate the config.
func ProvidersFromNames(names []string) []Provider {
	var out []Provider
	seen := map[string]bool{}
	for _, raw := range names {
		name := strings.ToLower(strings.TrimSpace(raw))
		if name == "" || name == "none" || seen[name] {
			continue
		}
		seen[name] = true
		switch name {
		case SourceLRCLIB:
			out = append(out, NewLRCLIB())
		case SourceNetEase:
			out = append(out, NewNetEase())
		case SourceQQ:
			out = append(out, NewQQ())
		}
	}
	return out
}

// KnownProvider reports whether name is a supported provider.
func KnownProvider(name string) bool {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case SourceLRCLIB, SourceNetEase, SourceQQ, "none":
		return true
	}
	return false
}
