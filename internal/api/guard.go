package api

import (
	"net/http"
	"strconv"
)

// contentSecurityPolicy stops injected scripts while allowing what the app uses.
//
//   - 'wasm-unsafe-eval' allows WebAssembly for web players, but not eval.
//   - style-src-attr allows style="..." attributes, but not <style> elements.
//   - Workers follow the policy sent with their own script, which is one reason
//     this is sent with every response and not only with the page.
const contentSecurityPolicy = "default-src 'none'; " +
	"script-src 'self' 'wasm-unsafe-eval'; " +
	"worker-src 'self'; " +
	"style-src 'self'; style-src-attr 'unsafe-inline'; " +
	"img-src 'self' blob: data:; " +
	"media-src 'self' blob:; " +
	"font-src 'self'; " +
	"connect-src 'self'; " +
	"manifest-src 'self'; " +
	"base-uri 'none'; form-action 'self'; frame-ancestors 'none'"

// guard protects every route from other websites open in the same browser.
// Agents and other non-browser clients don't send Origin or Sec-Fetch-Site, so
// only the Host check affects them.
func guard(port int, next http.Handler) http.Handler {
	suffix := ":" + strconv.Itoa(port)
	hosts := map[string]bool{"localhost" + suffix: true, "127.0.0.1" + suffix: true}
	if port == 80 { // Browsers leave out the default port.
		hosts["localhost"], hosts["127.0.0.1"] = true, true
	}

	// Rejects browser writes unless they are same-origin. Another port on
	// localhost is "same-site", which is still not same-origin, so it is rejected.
	writes := http.NewCrossOriginProtection()
	writes.SetDenyHandler(http.HandlerFunc(denyCrossOrigin))
	protected := writes.Handler(next)

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Content-Security-Policy", contentSecurityPolicy)
		h.Set("Cross-Origin-Resource-Policy", "same-origin")

		// An exact match stops DNS rebinding, where a website's own domain name
		// points to 127.0.0.1 and the browser treats the board as that website.
		if !hosts[r.Host] {
			writeError(w, http.StatusForbidden, "This address isn't allowed. Use http://127.0.0.1"+suffix+" or http://localhost"+suffix+".")
			return
		}
		// CrossOriginProtection always allows GET and OPTIONS. Browsers already
		// stop other sites from reading the answers, but this also stops them
		// from embedding media or holding event streams open. Ordinary links to
		// the board are navigations, so they still work.
		switch r.Header.Get("Sec-Fetch-Site") {
		case "cross-site", "same-site":
			if r.Header.Get("Sec-Fetch-Mode") != "navigate" {
				denyCrossOrigin(w, r)
				return
			}
		}
		protected.ServeHTTP(w, r)
	})
}

func denyCrossOrigin(w http.ResponseWriter, _ *http.Request) {
	writeError(w, http.StatusForbidden, "Requests from other websites aren't allowed.")
}
