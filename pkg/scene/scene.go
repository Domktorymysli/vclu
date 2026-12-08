// Package scene is the contract of the dashboard's scene widget (ticket #228): a drawing described
// by data that every client (the panel, the Android and iOS apps) draws and animates the same way.
//
// The rules a client computes are here as code, so that they have one reference: seeds and random
// numbers, formatting, colours and theme tokens, bindings, behaviours, dragging, and the regions a
// viewer can tap. Validate checks a scene before it reaches a client and Version gives the
// vocabulary version it needs. docs/scene-contract.md describes the format; testdata/vectors.json
// and testdata/fixtures are what the clients test their renderers against.
package scene

// Version is the highest vocabulary version this package knows. The vocabulary only grows: a new
// element gets the next version, an existing one never changes meaning.
const Version = 1

// Limits of one scene; a scene over them fails validation.
const (
	MaxNodes        = 2000       // nodes, symbols' included
	MaxDrawn        = 5000       // nodes drawn in a frame: per use, member and particle
	MaxDepth        = 24         // groups inside each other
	MaxSchool       = 60         // members of one school
	MaxParticles    = 80         // live particles of one emitter
	MaxText         = 200        // characters of one text
	MaxImageDataURI = 256 << 10  // bytes of an image given as a data URI
	MaxSceneJSON    = 1024 << 10 // bytes of a scene's JSON
)
