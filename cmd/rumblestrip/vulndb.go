package main

// WHY: the dependencies gate reads the live vulnerability database. The
// proofs build rumblestrip with this file replaced, so that it reads their
// snapshot and a new advisory changes no proof. No flag reaches it, so an
// app's gate always reads the live one.
const vulnDB = ""
