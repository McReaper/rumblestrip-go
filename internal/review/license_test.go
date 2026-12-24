package review_test

import (
	"testing"

	"github.com/McReaper/rumblestrip-go/internal/review"
)

// WHY: the sheet names a new dependency's license from its file's text;
// one that's copyleft, or none known, is what the owner must not miss.
func TestLicenseNameKnowsTheCommonLicensesByTheirText(t *testing.T) {
	for text, want := range map[string]string{
		"The MIT License (MIT)\n\nPermission is hereby granted, free of charge, to any person":                    "MIT",
		"                                 Apache License\n                           Version 2.0, January 2004":   "Apache-2.0",
		"Redistribution and use in source and binary forms, with or without\nmodification... Neither the name of": "BSD-3-Clause",
		"Redistribution and use in source and binary forms, with or without modification, are permitted":          "BSD-2-Clause",
		"                    GNU GENERAL PUBLIC LICENSE\n                       Version 3, 29 June 2007":          "GPL",
		"                   GNU LESSER GENERAL PUBLIC LICENSE\n... the GNU General Public License":                "LGPL",
		"                    GNU AFFERO GENERAL PUBLIC LICENSE\n... the GNU General Public License":               "AGPL",
		"Mozilla Public License Version 2.0\n==================================":                                  "MPL-2.0",
		"Permission to use, copy, modify, and/or distribute this software for any\npurpose with or without fee":   "ISC",
		"This is free and unencumbered software released into the public domain.":                                 "Unlicense",
		"All rights reserved. Ask us before you use this.":                                                        "",
	} {
		if got := review.LicenseName(text); got != want {
			t.Errorf("LicenseName(%.40q) = %q, want %q", text, got, want)
		}
	}
}
