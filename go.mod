module github.com/neyzerth/gameap-plugin-readystate

go 1.27

require (
	github.com/gameap/gameap v0.0.0
	github.com/tetratelabs/wazero v1.12.0
)

require (
	github.com/knqyf263/go-plugin v0.9.0 // indirect
	github.com/planetscale/vtprotobuf v0.6.1-0.20240319094008-0393e58bdf10 // indirect
	golang.org/x/net v0.63.0 // indirect
	golang.org/x/sys v0.50.0 // indirect
	golang.org/x/text v0.44.0 // indirect
	google.golang.org/genproto/googleapis/rpc v0.0.0-20261202194610-22e8acf14972 // indirect
	google.golang.org/grpc v1.85.0 // indirect
	google.golang.org/protobuf v1.36.12 // indirect
)

// The plugin SDK lives inside the panel repository and is not published as a
// versioned module, so a plugin builds against a local checkout:
//
//	make deps     # clones gameap at GAMEAP_VERSION into .deps/gameap
//
// Point this at any checkout of the panel you want to build against.
replace github.com/gameap/gameap => ./.deps/gameap
