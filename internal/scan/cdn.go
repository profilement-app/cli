package scan

import (
	"regexp"
	"strings"
)

// templateEndings are the files that load libraries from a CDN (<script src="https://cdn.jsdelivr.net/npm/…">).
var templateEndings = []string{
	".html", ".htm", ".twig", ".blade.php", ".phtml", ".tpl", ".erb", ".hbs", ".njk", ".cshtml", ".razor", ".jinja",
	".j2", ".vue", ".svelte", ".astro", ".jsp", ".gohtml", ".tmpl", ".liquid",
}

var (
	// npmCDN are CDNs that serve npm packages by name: //cdn.jsdelivr.net/npm/chart.js@4.5.1/dist/chart.umd.min.js.
	npmCDN = regexp.MustCompile(`(?i)//(?:cdn\.jsdelivr\.net/npm|unpkg\.com|esm\.sh|cdn\.skypack\.dev)/([^\s"'<>()?#]+)`)
	// cdnjs serves libraries by its own names, mostly npm's: //cdnjs.cloudflare.com/ajax/libs/jquery/3.7.1/jquery.min.js.
	cdnjs     = regexp.MustCompile(`(?i)//cdnjs\.cloudflare\.com/ajax/libs/([^/\s"'<>]+)/([^/\s"'<>]+)/`)
	jqueryCDN = regexp.MustCompile(`(?i)//code\.jquery\.com/jquery-(\d+(?:\.\d+)*)`)
	// bootstrapCDN is the old Bootstrap and Font Awesome CDN.
	bootstrapCDN = regexp.MustCompile(`(?i)//(?:stackpath|maxcdn|netdna)\.bootstrapcdn\.com/(bootstrap|font-awesome)/(\d[\w.]*)/`)
	// npmPackageName is a (scoped) npm package's name; anything else (a template expression) is no package.
	npmPackageName = regexp.MustCompile(`^(@[a-z0-9][\w.-]*/)?[a-z0-9][\w.-]*$`)
)

// hostedScripts are scripts of a service, loaded from its own address.
var hostedScripts = []struct{ address, name string }{
	{"//cdn.tailwindcss.com", "Tailwind CSS"}, {"//js.stripe.com", "Stripe"}, {"//maps.googleapis.com/maps/api/js", "Google Maps"},
	{"//www.googletagmanager.com", "Google Tag Manager"}, {"//www.google.com/recaptcha", "reCAPTCHA"},
	{"//challenges.cloudflare.com/turnstile", "Cloudflare Turnstile"}, {"//www.paypal.com/sdk/js", "PayPal"},
}

// isTemplate says whether a file is a template or page that may load libraries from a CDN.
func isTemplate(lower string) bool {
	for _, ending := range templateEndings {
		if strings.HasSuffix(lower, ending) {
			return true
		}
	}

	return false
}

// cdnTerms are the libraries and services a template loads from CDNs, with the version the address names.
func cdnTerms(path, relative string) []Term {
	content := readFile(path)

	if !strings.Contains(content, "//") {
		return nil
	}

	var terms []Term
	add := func(pkg, version string) {
		pkg = strings.ToLower(pkg)

		if npmPackageName.MatchString(pkg) {
			terms = append(terms, Term{Name: displayName("npm", pkg), Package: pkg, Version: version, File: relative})
		}
	}

	for _, match := range npmCDN.FindAllStringSubmatch(content, -1) {
		add(cdnPackage(match[1]))
	}

	for _, match := range cdnjs.FindAllStringSubmatch(content, -1) {
		add(match[1], versionOf(match[2]))
	}

	for _, match := range jqueryCDN.FindAllStringSubmatch(content, -1) {
		add("jquery", match[1])
	}

	for _, match := range bootstrapCDN.FindAllStringSubmatch(content, -1) {
		add(match[1], versionOf(match[2]))
	}

	lower := strings.ToLower(content)

	for _, script := range hostedScripts {
		if strings.Contains(lower, script.address) {
			terms = append(terms, Term{Name: script.name, File: relative})
		}
	}

	return terms
}

// cdnPackage is the package and version of a CDN path ("chart.js@4.5.1/dist/x.js" → "chart.js", "4.5.1";
// "@tailwindcss/browser@4" → "@tailwindcss/browser", "4").
func cdnPackage(rest string) (string, string) {
	segments := strings.Split(rest, "/")
	first := segments[0]

	if strings.HasPrefix(first, "@") && len(segments) > 1 {
		first += "/" + segments[1]
	}

	if at := strings.LastIndex(first, "@"); at > 0 {
		return first[:at], versionOf(first[at+1:])
	}

	return first, ""
}
