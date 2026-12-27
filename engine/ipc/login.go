package ipc

// ImportLogin is a host request on a broker started solely for sign-in.
const ImportLogin = "login.import"

type LoginCookie struct {
	Name, Value, Domain, Path, SameSite, Partition string
	HostOnly, Secure, HTTPOnly                     bool
	Expiry                                         int64 // Unix seconds, zero for a session
}

type Login struct {
	Cookies []LoginCookie
	Origin  string
	Storage [][2]string
	Skipped int
}

type LoginResult struct {
	Cookies, Sites, Skipped int
}
