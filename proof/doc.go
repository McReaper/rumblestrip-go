// Package proof runs every tool Rumblestrip names on the template and
// checks each one reports exactly what the cases expect: nothing on
// the template, and each case's annotated findings on its violation.
//
// A case is a directory under proof/cases holding the files it adds to a
// copy of the template, a <file>.patch for each template file it changes,
// and a want.txt listing its findings, one per line:
//
//	<tool>/<rule> <file>:<line> <regexp matching the message>
//
// The file's name may hold spaces. The line is a number, or a Go string:
// the one line of the file that holds it, as the case leaves the file, or
// as the template has it when the case removes it. Lines starting with #
// are comments. "!isolated" runs the case alone, rather than with the
// others. "!delete <path>" removes a clean file or folder first.
// "!expect-none <tool>" wants no finding from that tool. "!uncommitted"
// leaves a guard case's change in the working tree, uncommitted.
//
// A patch is a unified diff without line numbers. Each hunk starts at a
// line starting with @@; what comes before the first is a comment. The
// lines a hunk keeps and removes must be in the file once, and "..." in
// one stands for any text. A hunk that keeps and removes none adds its
// lines at the end. A case never copies a template file whole: nothing
// would keep the copy in step with the template.
//
// A go.mod patch takes the template's go and toolchain lines and its
// version of each module both require, so that Renovate moving the
// template never breaks the case: a line ending in "// proof: <why>"
// keeps the version it pins. A case's go.sum holds only the lines of
// what it pins so; the template's holds the rest.
//
// govulncheck reads testdata/vulndb, a snapshot of the vulnerability
// database, so that a new advisory changes no finding: the proofs run, and
// build rumblestrip, with it. It holds the advisories m8-vulnerable-dep
// calls, as golang.org/x/vulndb has them in data/osv, in the layout
// govulncheck reads: ID/<id>.json, and index/modules.json listing each by
// module with the version that fixes it. Another advisory is copied in the
// same way, from a newer golang.org/x/vulndb.
package proof
