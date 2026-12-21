package main

// OpenBSD has no extended-attribute API.
func copyAttributes(from, to int) error { return nil }
