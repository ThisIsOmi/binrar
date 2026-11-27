module github.com/ThisIsOmi/binrar

go 1.24

replace golang.org/x/sys => github.com/golang/sys v0.30.0

replace golang.org/x/text => github.com/golang/text v0.22.0

replace golang.org/x/sync => github.com/golang/sync v0.11.0

replace go4.org => github.com/go4org/go4 v0.0.0-20230225012048-214862532bf5

replace gopkg.in/check.v1 => github.com/go-check/check v0.0.0-20201130134442-10cb98267c6c

replace gopkg.in/yaml.v3 => github.com/go-yaml/yaml v0.0.0-20220527083530-f6f7691b1fde

replace cloud.google.com/go => ./stubs/cloud_google_com_go

replace cloud.google.com/go/storage => ./stubs/cloud_google_com_go_storage

replace golang.org/x/net => ./stubs/golang_org_x_net

replace golang.org/x/oauth2 => ./stubs/golang_org_x_oauth2

replace google.golang.org/api => ./stubs/google_golang_org_api

require (
	github.com/andybalholm/brotli v1.1.1
	github.com/bodgit/sevenzip v1.6.0
	github.com/klauspost/compress v1.18.0
	github.com/lxn/walk v0.0.0-20210112085537-c389da54e794
	github.com/nwaples/rardecode/v2 v2.4.6
	github.com/pierrec/lz4/v4 v4.1.21
	github.com/ulikunitz/xz v0.5.17
	golang.org/x/sys v0.5.0
)

require (
	github.com/bodgit/plumbing v1.3.0 // indirect
	github.com/bodgit/windows v1.0.1 // indirect
	github.com/hashicorp/errwrap v1.0.0 // indirect
	github.com/hashicorp/go-multierror v1.1.1 // indirect
	github.com/hashicorp/golang-lru/v2 v2.0.7 // indirect
	github.com/lxn/win v0.0.0-20210218163916-a377121e959e // indirect
	go4.org v0.0.0-20200411211856-f5505b9728dd // indirect
	golang.org/x/text v0.20.0 // indirect
	gopkg.in/Knetic/govaluate.v3 v3.0.0-00010101000000-000000000000 // indirect
)

replace gopkg.in/Knetic/govaluate.v3 => github.com/Knetic/govaluate v3.0.0+incompatible
