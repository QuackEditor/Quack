// Package remotehost describes the startup request on the private SSH pipe.
// No project path, tool argument or URL is interpolated into a shell script.
package remotehost

import "github.com/QuackEditor/Quack/internal/toolpath"

const Protocol = 1

type Request struct {
	To                string            `json:",omitempty"`
	Revision          string            `json:",omitempty"`
	Approved          toolpath.Location `json:",omitzero"`
	Args              []string          `json:",omitempty"`
	InputSize         int               `json:",omitempty"`
	Target            string            `json:",omitempty"`
	Directory         bool              `json:",omitempty"`
	Git               GitRequest        `json:",omitzero"`
	Op, Root, Command string
	Protocol          int
}

type Reply struct {
	Revision        string            `json:",omitempty"`
	Git             GitReply          `json:",omitzero"`
	Metadata        map[string][]byte `json:",omitempty"`
	OS, Arch, Error string
	Protocol        int
	Tool, Node      toolpath.Location
}
