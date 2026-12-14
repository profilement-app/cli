package scan

import "testing"

func TestATermCarriesTheLineNamingItItsEcosystemAndHowItWasFound(t *testing.T) {
	found := byName(t, write(t, map[string]string{
		"composer.json": `{
    "require": {
        "php": "^8.4",
        "acme/quuxware": "^1.0"
    }
}`,
		"ads.json": `{
    "require": ["{{{web}}}/database/mysql/8.4.json"],
    "extensions": {"web": "^1.0"},
    "shop": {"imageName": "cosyses/ubuntu", "imageTag": "26.04"},
    "database": {"databasePassword": "secret-mysql"}
}`,
		"bin/deploy.sh": "#!/bin/bash\nrsync -a build/ server:/srv/\n",
		"a.py":          "", "b.py": "", "c.py": "",
	}))

	if python := found["Python"]; python.FoundBy != "file-type" || python.Quote != "" {
		t.Errorf("Python from its files: %+v", python)
	}

	for name, want := range map[string]Term{
		"quuxware":     {Quote: `"acme/quuxware": "^1.0"`, Ecosystem: "composer", FoundBy: "dependency"},
		"PHP Composer": {Ecosystem: "composer", FoundBy: "manifest"},
		"Anodosys":     {Quote: `"extensions": {"web":"^1.0"}`, FoundBy: "config-file"},
		"MySQL":        {Quote: `"require": ["{{{web}}}/database/mysql/8.4.json"],`, FoundBy: "config-file"},
		"rsync":        {Quote: "rsync -a build/ server:/srv/", FoundBy: "command"},
		"PHP":          {Quote: `"php": "^8.4",`, Ecosystem: "composer", FoundBy: "manifest"},
		"Ubuntu":       {Quote: `"shop": {"imageName": "cosyses/ubuntu", "imageTag": "26.04"},`, FoundBy: "config-file"},
	} {
		term, ok := found[name]

		if !ok {
			t.Errorf("%s not found in %v", name, found)

			continue
		}

		if term.Quote != want.Quote || term.Ecosystem != want.Ecosystem || term.FoundBy != want.FoundBy {
			t.Errorf("%s: got quote %q, ecosystem %q, found by %q; want %q, %q, %q", name, term.Quote, term.Ecosystem,
				term.FoundBy, want.Quote, want.Ecosystem, want.FoundBy)
		}
	}
}

func TestAQuoteIsNeverALineThatLooksSecret(t *testing.T) {
	found := byName(t, write(t, map[string]string{
		"deploy.sh": "#!/bin/bash\nrsync --password-file=/etc/rsync.secret -a build/ server:/srv/\nrsync -a assets/ server:/srv/\n",
	}))

	if quote := found["rsync"].Quote; quote != "rsync -a assets/ server:/srv/" {
		t.Errorf("quote: %q", quote)
	}
}

func TestAQuoteIsTheDependencyLineNotACommentAScriptOrAPartOfAWord(t *testing.T) {
	found := byName(t, write(t, map[string]string{
		"package.json":  "{\n  \"scripts\": {\"build\": \"vite build\"},\n  \"devDependencies\": {\n    \"vite\": \"^8.0\"\n  }\n}",
		"bin/backup.sh": "#!/bin/bash\n# Copies the dump over rsync.\nrsync_options=-a\nrsync $rsync_options dump/ server:/srv/\n",
		"artisan":       "#!/usr/bin/env php\n<?php\ndefine('LARAVEL_START', microtime(true));\n",
	}))

	if quote := found["Vite"].Quote; quote != `"vite": "^8.0"` {
		t.Errorf("Vite: %q", quote)
	}

	if quote := found["rsync"].Quote; quote != "rsync $rsync_options dump/ server:/srv/" {
		t.Errorf("rsync: %q", quote)
	}

	if quote := found["Laravel"].Quote; quote != "" {
		t.Errorf("Laravel: %q", quote)
	}
}

func TestAPackageBringsTheDescriptionAndHomepageItsLockOrInstalledManifestGives(t *testing.T) {
	terms, err := Folder(write(t, map[string]string{
		"composer.json": `{"require": {"acme/quuxware": "^1.0", "acme/frobber": "^2.0", "acme/hidden": "^1.0"}}`,
		"composer.lock": `{"packages": [
    {"name": "acme/quuxware", "version": "1.2.3", "description": "Quuxes  the\nwidgets.", "homepage": "https://quux.example.com/",
     "dist": {"type": "zip"}, "source": {"url": "https://github.com/acme/quuxware.git"}},
    {"name": "acme/frobber", "version": "2.0.1", "dist": {"type": "zip"},
     "source": {"url": "https://user:pass@github.com/acme/frobber.git"}},
    {"name": "acme/hidden", "version": "1.0.0", "dist": {"type": "zip"}, "source": {"url": "git@github.com:acme/hidden.git"}}
]}`,
		"package.json":                          `{"dependencies": {"left-padder": "^1.0", "@acme/gizmo": "^3.0", "absent": "^1.0"}}`,
		"node_modules/left-padder/package.json": `{"description": "Pads on the left.", "repository": {"type": "git", "url": "git+https://github.com/someone/left-padder.git"}}`,
		"node_modules/@acme/gizmo/package.json": `{"description": "Gizmos.", "homepage": "https://gizmo.example.com", "repository": "github:acme/gizmo"}`,
	}))

	if err != nil {
		t.Fatal(err)
	}

	byPackage := map[string]Term{}

	for _, term := range terms {
		byPackage[term.Package] = term
	}

	for pkg, want := range map[string]details{
		"acme/quuxware": {"Quuxes the widgets.", "https://quux.example.com/"},
		"acme/frobber":  {"", "https://github.com/acme/frobber"},
		"acme/hidden":   {"", ""},
		"left-padder":   {"Pads on the left.", "https://github.com/someone/left-padder"},
		"@acme/gizmo":   {"Gizmos.", "https://gizmo.example.com"},
		"absent":        {"", ""},
	} {
		term, ok := byPackage[pkg]

		if !ok {
			t.Errorf("%s not found in %v", pkg, terms)

			continue
		}

		if term.Description != want.description || term.URL != want.url {
			t.Errorf("%s: got %q %q, want %q %q", pkg, term.Description, term.URL, want.description, want.url)
		}
	}
}
