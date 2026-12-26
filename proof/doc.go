// Package proof runs every tool Rumblestrip names on the template and
// checks each one reports exactly what the cases expect: nothing on
// the template, and each case's annotated findings on its violation.
//
// A case is a directory under proof/cases holding the files it adds to (or
// replaces in) a copy of the template, and a want.txt listing its findings,
// one per line:
//
//	<tool>/<rule> <file>:<line> <regexp matching the message>
//
// The file's name may hold spaces. Lines starting with # are comments.
// "!isolated" runs the case alone, rather than with the others. "!delete
// <file>" removes a clean file first. "!expect-none <tool>" wants no
// finding from that tool. "!uncommitted" leaves a guard case's change in
// the working tree, uncommitted.
//
// A case's go.mod takes the template's go and toolchain lines and its
// version of each module both require, so that Renovate moving the
// template never breaks the case: a line ending in "// proof: <why>"
// keeps the version it pins. A case's go.sum holds only the lines of
// what it pins so; the template's holds the rest.
package proof
