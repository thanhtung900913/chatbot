package jwt

// Claims holds the identity and revocation fields decoded from a JWT
// already verified at the API gateway (Kong).
type Claims struct {
	Subject string `json:"sub"`
	ID      string `json:"jti"`
}
