package main

import (
	"net/http"
	"strings"
)

// clientProfile captures how one client class reads the catalog:
// its default page size, the image width it asks for, and whether
// it speaks the legacy field layout. Profiles are data, so adding a
// client class is a table entry rather than a code branch.
type clientProfile struct {
	Name         string
	DefaultLimit int
	ImageWidth   int
	Legacy       bool
}

// clientProfiles is the negotiated defaults table for the classes
// the field guide ships to. Desktop readers get wide pages and
// images, mobile readers get the compact treatment, and the native
// app sits between the two.
var clientProfiles = map[string]clientProfile{
	"desktop": {Name: "desktop", DefaultLimit: 20, ImageWidth: 1280},
	"mobile":  {Name: "mobile", DefaultLimit: 10, ImageWidth: 480},
	"native":  {Name: "native", DefaultLimit: 20, ImageWidth: 800},
}

// fallbackProfile serves unknown or missing client classes with the
// mobile safe defaults.
var fallbackProfile = clientProfile{Name: "mobile", DefaultLimit: 10, ImageWidth: 480}

// header names the client negotiation reads.
const (
	headerClientClass   = "X-Client-Class"
	headerClientVersion = "X-Client-Version"
	headerTraceID       = "X-Trace-Id"
	headerIdempotency   = "Idempotency-Key"
)

// resolveProfile maps request headers to a client profile. The
// class header selects page and image defaults; the version header
// marks legacy builds.
func resolveProfile(r *http.Request) clientProfile {
	class := strings.ToLower(strings.TrimSpace(r.Header.Get(headerClientClass)))
	profile, ok := clientProfiles[class]
	if !ok {
		profile = fallbackProfile
	}
	version := strings.TrimSpace(r.Header.Get(headerClientVersion))
	profile.Legacy = strings.HasPrefix(version, "1.")
	return profile
}

// profileNames lists the recognized classes for diagnostics output.
func profileNames() []string {
	names := make([]string, 0, len(clientProfiles))
	for name := range clientProfiles {
		names = append(names, name)
	}
	return names
}

// describeProfile renders a profile for the readiness payload.
func describeProfile(p clientProfile) map[string]any {
	return map[string]any{
		"name":          p.Name,
		"default_limit": p.DefaultLimit,
		"image_width":   p.ImageWidth,
		"legacy":        p.Legacy,
	}
}
