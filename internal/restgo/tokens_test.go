// Copyright 2026 Alexandre Mahdhaoui
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package restgo_test

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/hmac"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	_ "crypto/sha512"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

const (
	audience = "players.example.org"
	issuer   = "https://accounts.google.com"

	pauseBetweenFetches = 15 * time.Second
	passwordOfTheKeys   = "only-the-login-server-knows"
)

var textOfALibrary = regexp.MustCompile(`(reading the token header|reading the token claims|reading the key \\+".*?\\+"|names the algorithm|verifying the token against the key).*`)

var refusedBeforeTheNextLoad = regexp.MustCompile(`\Arefusing a token for GoogleVerifier: no published key has its key id, and the program loads the keys again in 1\ds\n\z`)

type fields = map[string]any

func encoded(value any) string {
	if text, isText := value.(string); isText {
		return base64.RawURLEncoding.EncodeToString([]byte(text))
	}

	text, err := json.Marshal(value)
	if err != nil {
		panic(err)
	}

	return base64.RawURLEncoding.EncodeToString(text)
}

type signer func(message []byte) []byte

func (s signer) token(header, claims any) string {
	message := encoded(header) + "." + encoded(claims)

	return message + "." + base64.RawURLEncoding.EncodeToString(s([]byte(message)))
}

func digest(hash crypto.Hash, message []byte) []byte {
	sum := hash.New()
	sum.Write(message)

	return sum.Sum(nil)
}

func must[T any](value T, err error) T {
	if err != nil {
		panic(err)
	}

	return value
}

func withRSA(key *rsa.PrivateKey, hash crypto.Hash) signer {
	return func(message []byte) []byte {
		return must(rsa.SignPKCS1v15(rand.Reader, key, hash, digest(hash, message)))
	}
}

func withPSS(key *rsa.PrivateKey, hash crypto.Hash, salt int) signer {
	return func(message []byte) []byte {
		return must(rsa.SignPSS(rand.Reader, key, hash, digest(hash, message), &rsa.PSSOptions{SaltLength: salt}))
	}
}

func withCurve(key *ecdsa.PrivateKey, hash crypto.Hash) signer {
	return func(message []byte) []byte {
		size := (key.Params().BitSize + 7) / 8

		r, s, err := ecdsa.Sign(rand.Reader, key, digest(hash, message))
		if err != nil {
			panic(err)
		}

		return append(r.FillBytes(make([]byte, size)), s.FillBytes(make([]byte, size))...)
	}
}

func withASN1(key *ecdsa.PrivateKey) signer {
	return func(message []byte) []byte {
		return must(ecdsa.SignASN1(rand.Reader, key, digest(crypto.SHA256, message)))
	}
}

func number(value *big.Int) string { return base64.RawURLEncoding.EncodeToString(value.Bytes()) }

func rsaKey(kid, algorithm string, key *rsa.PrivateKey) fields {
	return fields{"kty": "RSA", "kid": kid, "alg": algorithm, "use": "sig", "n": number(key.N), "e": number(big.NewInt(int64(key.E)))}
}

func curveKey(kid, algorithm, curve string, key *ecdsa.PrivateKey) fields {
	point := must(key.PublicKey.Bytes())[1:]
	half := len(point) / 2

	return fields{
		"kty": "EC", "kid": kid, "alg": algorithm, "crv": curve,
		"x": base64.RawURLEncoding.EncodeToString(point[:half]), "y": base64.RawURLEncoding.EncodeToString(point[half:]),
	}
}

func without(all fields, name string) fields { return with(all, name, nil) }

func with(all fields, name string, value any) fields {
	changed := fields{}
	for key, held := range all {
		changed[key] = held
	}

	changed[name] = value
	if value == nil {
		delete(changed, name)
	}

	return changed
}

type keySet struct {
	lock    sync.Mutex
	status  int
	body    string
	maxAge  string
	held    chan struct{}
	fetches map[string]int
}

func (k *keySet) hold() (release func()) {
	k.lock.Lock()
	defer k.lock.Unlock()

	k.held = make(chan struct{})

	return sync.OnceFunc(func() { close(k.held) })
}

func (k *keySet) whileItIsHeld() <-chan struct{} {
	k.lock.Lock()
	defer k.lock.Unlock()

	return k.held
}

func (k *keySet) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if held := k.whileItIsHeld(); held != nil {
		<-held
	}

	k.lock.Lock()
	defer k.lock.Unlock()

	k.fetches[r.URL.Path]++

	if k.maxAge != "" {
		w.Header().Set("Cache-Control", k.maxAge)
	}

	w.WriteHeader(k.status)
	_, _ = w.Write([]byte(k.body))
}

func (k *keySet) change(status int, body string) {
	k.lock.Lock()
	defer k.lock.Unlock()

	k.status, k.body = status, body
}

func (k *keySet) countOf(language string) int {
	k.lock.Lock()
	defer k.lock.Unlock()

	return k.fetches["/"+language]
}

func (k *keySet) fetchedOnce(t *testing.T) {
	t.Helper()

	for _, language := range []string{"Go", "Rust"} {
		if count := k.countOf(language); count != 1 {
			t.Errorf("%s fetches the keys %d times, want once", language, count)
		}
	}
}

type step struct {
	name  string
	token string
	want  string
}

func (k *keySet) play(t *testing.T, inGo, inRust *program, steps []step) {
	t.Helper()

	compared := comparison{}

	for _, s := range steps {
		answers := map[string]string{}

		for _, p := range []*program{inGo, inRust} {
			body := string(must(json.Marshal(fields{"token": s.token})))
			answer := send(t, p.players, request("POST", "/tokens", body))
			answers[p.language] = fmt.Sprintf("%s after %d fetches", textOfALibrary.ReplaceAllString(answer, "$1"), k.countOf(p.language))

			if !strings.HasPrefix(answer, s.want) {
				t.Errorf("%s: %s answers %s, want %s", s.name, p.language, answer, s.want)
			}
		}

		compared.check(t, s.name, answers["Go"], answers["Rust"])
	}
}

func startWithKeys(t *testing.T, set *keySet, programs ...*program) {
	t.Helper()

	set.fetches = map[string]int{}

	server := httptest.NewServer(set)
	t.Cleanup(server.Close)

	startWithAddress(t, strings.Replace(server.URL, "://", "://reader:"+passwordOfTheKeys+"@", 1), programs...)
}

func startWithAddress(t *testing.T, address string, programs ...*program) {
	t.Helper()

	for _, p := range programs {
		p.start(t, "--google-verifier-jwks-url="+address+"/"+p.language)

		printed := p.stderr

		t.Cleanup(func() {
			if text := string(must(os.ReadFile(printed))); strings.Contains(text, passwordOfTheKeys) {
				t.Errorf("%s prints the password of the login server: %s", p.language, shorten(text))
			}
		})
	}
}

func compareTokens(t *testing.T, inGo, inRust *program) {
	t.Helper()

	const accepted, refused, failed = "200 ", "401 ", `503 "{\"type\":\"unavailable\",\"status\":503,\"message\":\"the login server is not available, try again\"}"`

	key := must(rsa.GenerateKey(rand.Reader, 2048))
	other := must(rsa.GenerateKey(rand.Reader, 2048))
	weak := must(rsa.GenerateKey(rand.Reader, 1024))
	small := must(ecdsa.GenerateKey(elliptic.P256(), rand.Reader))
	large := must(ecdsa.GenerateKey(elliptic.P384(), rand.Reader))
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}

	edwards := fields{"kty": "OKP", "kid": "ed", "alg": "EdDSA", "crv": "Ed25519", "x": base64.RawURLEncoding.EncodeToString(public)}
	listed := string(must(json.Marshal(fields{"keys": []fields{
		rsaKey("rs256", "RS256", key), rsaKey("rs384", "RS384", key), rsaKey("rs512", "RS512", key),
		rsaKey("ps256", "PS256", key), rsaKey("ps384", "PS384", key), rsaKey("ps512", "PS512", key),
		curveKey("es256", "ES256", "P-256", small), curveKey("es384", "ES384", "P-384", large), edwards,
		rsaKey("weak", "RS256", weak), rsaKey("oaep", "RSA-OAEP", key), rsaKey("unknown", "XY", key), rsaKey("hs", "HS256", key),
		without(rsaKey("bare", "", key), "alg"), with(rsaKey("broken", "RS256", key), "n", "!!!"), without(rsaKey("without a kid", "RS256", key), "kid"),
		{"kty": "oct", "kid": "oct", "alg": "HS256", "k": encoded("a shared secret")},
	}})))

	claims := fields{"iss": issuer, "aud": audience, "sub": "google-123", "email": "ada@example.org", "email_verified": true, "exp": time.Now().Add(time.Hour).Unix()}
	header := func(kid, algorithm string) fields { return fields{"typ": "JWT", "kid": kid, "alg": algorithm} }
	signed := withRSA(key, crypto.SHA256)
	sign := func(changed any) string { return signed.token(header("rs256", "RS256"), changed) }
	good := sign(claims)
	parts := strings.Split(good, ".")
	seconds := func(after time.Duration) int64 { return time.Now().Add(after).Unix() }

	t.Run("a set of keys", func(t *testing.T) {
		set := &keySet{status: http.StatusOK, body: listed, maxAge: "public, max-age=x, max-age=3600"}
		startWithKeys(t, set, inGo, inRust)
		set.play(t, inGo, inRust, []step{
			{"no token", "", refused},
			{"a text", "not a token", refused},
			{"two parts", parts[0] + "." + parts[1], refused},
			{"four parts", good + ".x", refused},
			{"no key id", signed.token(without(header("", "RS256"), "kid"), claims), refused},
			{"a key id that is a number", signed.token(with(header("", "RS256"), "kid", 1), claims), refused},
			{"no algorithm", signed.token(without(header("rs256", ""), "alg"), claims), refused},
			{"RS256", good, accepted},
			{"RS256 again", good, accepted},
			{"RS384", withRSA(key, crypto.SHA384).token(header("rs384", "RS384"), claims), accepted},
			{"RS512", withRSA(key, crypto.SHA512).token(header("rs512", "RS512"), claims), accepted},
			{"PS256", withPSS(key, crypto.SHA256, rsa.PSSSaltLengthEqualsHash).token(header("ps256", "PS256"), claims), accepted},
			{"PS384", withPSS(key, crypto.SHA384, rsa.PSSSaltLengthEqualsHash).token(header("ps384", "PS384"), claims), accepted},
			{"PS512", withPSS(key, crypto.SHA512, rsa.PSSSaltLengthEqualsHash).token(header("ps512", "PS512"), claims), accepted},
			{"PS256 with a short salt", withPSS(key, crypto.SHA256, 8).token(header("ps256", "PS256"), claims), refused},
			{"ES256", withCurve(small, crypto.SHA256).token(header("es256", "ES256"), claims), accepted},
			{"ES384", withCurve(large, crypto.SHA384).token(header("es384", "ES384"), claims), accepted},
			{"ES256 in ASN.1", withASN1(small).token(header("es256", "ES256"), claims), refused},
			{"EdDSA", signer(func(message []byte) []byte { return ed25519.Sign(private, message) }).token(header("ed", "EdDSA"), claims), accepted},
			{"an unknown key id", signed.token(header("gone \"\n", "RS256"), claims), refused},
			{"another algorithm of the same key", withRSA(key, crypto.SHA384).token(header("rs256", "RS384"), claims), refused},
			{"no signature", encoded(header("rs256", "none")) + "." + parts[1] + ".", refused},
			{"the public key as a shared secret", signer(func(message []byte) []byte {
				sum := hmac.New(sha256.New, []byte(number(key.N)))
				sum.Write(message)

				return sum.Sum(nil)
			}).token(header("rs256", "HS256"), claims), refused},
			{"the published shared secret", signer(func(message []byte) []byte {
				sum := hmac.New(sha256.New, []byte("a shared secret"))
				sum.Write(message)

				return sum.Sum(nil)
			}).token(header("oct", "HS256"), claims), refused},
			{"a signature of another key", withRSA(other, crypto.SHA256).token(header("rs256", "RS256"), claims), refused},
			{"an empty signature", parts[0] + "." + parts[1] + ".", refused},
			{"a signature that is no base64", parts[0] + "." + parts[1] + ".!", refused},
			{"a signature with padding", good + "==", refused},
			{"a signature with a line break", good + "\n", refused},
			{"changed claims", parts[0] + "." + encoded(with(claims, "sub", "eve")) + "." + parts[2], refused},
			{"a weak key", withRSA(weak, crypto.SHA256).token(header("weak", "RS256"), claims), refused},
			{"a key for encryption", signed.token(header("oaep", "RS256"), claims), refused},
			{"a key with an unknown algorithm", signed.token(header("unknown", "RS256"), claims), refused},
			{"an RSA key with HS256", signed.token(header("hs", "HS256"), claims), refused},
			{"a key without an algorithm", signed.token(header("bare", "RS256"), claims), refused},
			{"a broken key", signed.token(header("broken", "RS256"), claims), refused},
			{"claims that are a list", sign("[]"), refused},
			{"claims that are no JSON", sign("{"), refused},
			{"claims with invalid UTF-8", sign("{\"sub\":\"\xff\"}"), refused},
			{"a sub with half a letter", sign(strings.Replace(string(must(json.Marshal(claims))), "google-123", `\ud800`, 1)), refused},
			{"a sub with the other half", sign(strings.Replace(string(must(json.Marshal(claims))), "google-123", `\udc00`, 1)), refused},
			{"a sub with both halves", sign(strings.Replace(string(must(json.Marshal(claims))), "google-123", `\ud83d\ude00`, 1)), accepted},
			{"a key id with half a letter", signed.token(`{"alg":"RS256","kid":"\ud800"}`, claims), refused},
			{"no sub", sign(without(claims, "sub")), refused},
			{"a sub that is a number", sign(with(claims, "sub", 1)), refused},
			{"an email in capital letters", sign(with(without(claims, "email"), "Email", "eve@example.org")), refused},
			{"no email_verified", sign(without(claims, "email_verified")), refused},
			{"email_verified is false", sign(with(claims, "email_verified", false)), refused},
			{"email_verified is a text", sign(with(claims, "email_verified", "true")), refused},
			{"no exp", sign(without(claims, "exp")), refused},
			{"exp is a text", sign(with(claims, "exp", "9999999999")), refused},
			{"exp is negative", sign(with(claims, "exp", -1)), refused},
			{"exp is a fraction", sign(with(claims, "exp", float64(seconds(time.Hour))+0.5)), accepted},
			{"exp is far away", sign(with(claims, "exp", 1e15)), accepted},
			{"exp is above 64 bits", sign(with(claims, "exp", 1e30)), refused},
			{"expired inside of the leeway", sign(with(claims, "exp", seconds(-30*time.Second))), accepted},
			{"expired", sign(with(claims, "exp", seconds(-90*time.Second))), refused},
			{"expired and not verified", sign(with(with(claims, "exp", 1), "email_verified", false)), refused},
			{"not valid yet", sign(with(claims, "nbf", seconds(time.Hour))), accepted},
			{"no iss", sign(without(claims, "iss")), refused},
			{"iss is a number", sign(with(claims, "iss", 1)), refused},
			{"the second issuer", sign(with(claims, "iss", "accounts.google.com")), accepted},
			{"another issuer", sign(with(claims, "iss", "https://example.org")), refused},
			{"a list of issuers", sign(with(claims, "iss", []string{"x", issuer})), accepted},
			{"no aud", sign(without(claims, "aud")), refused},
			{"another audience", sign(with(claims, "aud", "x")), refused},
			{"a list of audiences", sign(with(claims, "aud", []string{"x", audience})), accepted},
			{"an empty list of audiences", sign(with(claims, "aud", []string{})), refused},
			{"a list of audiences with a number", sign(with(claims, "aud", []any{audience, 1})), refused},
		})
	})

	unknown := signed.token(header("gone", "RS256"), claims)

	t.Run("a set without max-age that goes away", func(t *testing.T) {
		set := &keySet{status: http.StatusOK, body: listed}
		startWithKeys(t, set, inGo, inRust)
		set.play(t, inGo, inRust, []step{{"the first token", good, accepted}, {"an unknown key id", unknown, refused}})
		set.change(http.StatusInternalServerError, listed)
		set.play(t, inGo, inRust, []step{{"a token of a known key", good, accepted}, {"an unknown key id again", unknown, refused}})
		set.fetchedOnce(t)

		otherGo, otherRust := *inGo, *inRust
		rotated := &keySet{status: http.StatusOK, body: listed}
		startWithKeys(t, rotated, &otherGo, &otherRust)
		rotated.play(t, &otherGo, &otherRust, []step{{"a token of the old key", good, accepted}, {"a token of the next key", unknown, refused}})
		rotated.change(http.StatusOK, strings.Replace(listed, `"rs256"`, `"gone"`, 1))

		for _, p := range []*program{&otherGo, &otherRust} {
			if printed := string(must(os.ReadFile(p.stderr))); !refusedBeforeTheNextLoad.MatchString(printed) {
				t.Errorf("%s refuses a token of a key that it does not know yet and prints %q", p.language, printed)
			}
		}

		time.Sleep(pauseBetweenFetches + time.Second)
		rotated.play(t, &otherGo, &otherRust, []step{{"a token of the new key after the pause", unknown, accepted}, {"a token of the withdrawn key", good, refused}})
		set.play(t, inGo, inRust, []step{
			{"the first token after the pause", good, failed},
			{"the second token after the pause", good, failed},
			{"an unknown key id after the pause", unknown, failed},
			{"no token after the pause", "", refused},
		})
		set.change(http.StatusOK, listed)

		time.Sleep(pauseBetweenFetches + time.Second)
		set.play(t, inGo, inRust, []step{{"a token when the login server is back", good, accepted}, {"an unknown key id when the login server is back", unknown, refused}})
	})

	secret := passwordOfTheKeys
	failing := httptest.NewServer(&keySet{status: http.StatusInternalServerError, fetches: map[string]int{}})
	t.Cleanup(failing.Close)

	untrusted := httptest.NewTLSServer(failing.Config.Handler)
	t.Cleanup(untrusted.Close)

	redirecting := httptest.NewServer(http.RedirectHandler("http://reader:"+secret+"@127.0.0.1:1/keys", http.StatusFound))
	t.Cleanup(redirecting.Close)

	for name, address := range map[string]string{
		"a secret as the name of the user":      strings.Replace(failing.URL, "://", "://"+secret+"@", 1),
		"a certificate that nobody trusts":      strings.Replace(untrusted.URL, "://", "://reader:"+secret+"@", 1),
		"a redirect to a server that is away":   strings.Replace(redirecting.URL, "://", "://reader:"+secret+"@", 1),
		"an address that is no URL":             "http://reader:" + secret + "@[",
		"an address with one slash":             "http:/reader:" + secret + "@127.0.0.1:1/keys",
		"an address without a slash":            "http:reader:" + secret + "@127.0.0.1:1/keys",
		"an address with three slashes":         "http:///reader:" + secret + "@127.0.0.1:1/keys",
		"an address without a scheme":           "reader:" + secret + "@127.0.0.1:1/keys",
		"an address with # inside the password": "http://reader:1#" + secret + "@127.0.0.1:1/keys",
	} {
		t.Run(name, func(t *testing.T) {
			startWithAddress(t, address, inGo, inRust)
			(&keySet{fetches: map[string]int{}}).play(t, inGo, inRust, []step{{"a token", good, failed}, {"another token", good, failed}})
			printTheSetting(t, inGo, inRust)
		})
	}

	for name, letters := range map[string]string{"a key set that is not valid UTF-8": "X\xffY", "a key set with half a letter": `X\ud800Y`} {
		t.Run(name, func(t *testing.T) {
			set := &keySet{status: http.StatusOK, body: strings.Replace(listed, `"XY"`, `"`+letters+`"`, 1)}
			startWithKeys(t, set, inGo, inRust)
			set.play(t, inGo, inRust, []step{{"a token", good, failed}})
		})
	}

	for _, maxAge := range []string{"max-age=0", "max-age=1", "max-age=18446744073709551615", "max-age=18446744073709551616"} {
		t.Run(maxAge, func(t *testing.T) {
			set := &keySet{status: http.StatusOK, body: listed, maxAge: maxAge}
			startWithKeys(t, set, inGo, inRust)
			set.play(t, inGo, inRust, []step{{"the first token", good, accepted}, {"an unknown key id", unknown, refused}, {"the second token", good, accepted}})
			set.fetchedOnce(t)
		})
	}

	t.Run("many tokens at the same time", func(t *testing.T) {
		set := &keySet{status: http.StatusOK, body: listed}
		startWithKeys(t, set, inGo, inRust)

		for _, p := range []*program{inGo, inRust} {
			var (
				running  sync.WaitGroup
				answered atomic.Int32
			)

			release := set.hold()
			defer release()

			for range 200 {
				running.Go(func() {
					if answer := send(t, p.players, request("POST", "/tokens", `{"token":"`+good+`"}`)); !strings.HasPrefix(answer, accepted) {
						t.Errorf("%s answers %s", p.language, answer)
					}

					answered.Add(1)
				})
			}

			time.Sleep(2 * time.Second)

			for _, path := range []string{"/healthz", "/readyz"} {
				if answer := send(t, p.health, request("GET", path, "")); !strings.HasPrefix(answer, accepted) {
					t.Errorf("%s answers %s to %s while 200 logins wait for the keys", p.language, answer, path)
				}
			}

			answer := send(t, p.notes, request("GET", "/notes/nobody", ""))
			if !strings.HasPrefix(answer, "404 ") {
				t.Errorf("the other server of the %s program answers %s while 200 logins wait for the keys", p.language, answer)
			}

			if count := answered.Load(); count > 0 {
				t.Errorf("%s answers the other requests only after %d of 200 logins", p.language, count)
			}

			release()
			running.Wait()
		}

		set.fetchedOnce(t)
	})

	for name, body := range map[string]string{"a set that is no JSON": "x", "a set without keys": "{}", "a set with an empty list": `{"keys":[]}`} {
		t.Run(name, func(t *testing.T) {
			want := failed
			if name == "a set with an empty list" {
				want = refused
			}

			set := &keySet{status: http.StatusOK, body: body}
			startWithKeys(t, set, inGo, inRust)
			set.play(t, inGo, inRust, []step{{"a token", good, want}, {"another token", good, want}})

			if want == failed {
				printTheSetting(t, inGo, inRust)
			}
		})
	}
}

func printTheSetting(t *testing.T, programs ...*program) {
	t.Helper()

	for _, p := range programs {
		if printed := string(must(os.ReadFile(p.stderr))); !strings.Contains(printed, "googleVerifierJwksUrl") {
			t.Errorf("%s does not print the name of the setting: %s", p.language, printed)
		}
	}
}
