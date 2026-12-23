// Package packaging contains the public trust anchor used for signed updates.
package packaging

import _ "embed"

//go:embed preview/public.pem
var PublicKey string
