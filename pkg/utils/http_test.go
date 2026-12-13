/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package utils

import "testing"

func TestPathEscape(t *testing.T) {
	type args struct {
		path string
	}
	tests := []struct {
		name string
		args args
		want string
	}{
		{"Simple path", args{path: "/test/"}, "/test/"},
		{"Simple path", args{path: "/test"}, "/test"},
		{"Simple path", args{path: "test/"}, "test/"},

		{"Complex path", args{path: "/test:try/#then/:false!"}, "/test%3Atry/%23then/%3Afalse%21"},
		{"Complex path", args{path: "test:try/#then/:false!"}, "test%3Atry/%23then/%3Afalse%21"},
		{"Complex path", args{path: "test:try/#then/:false!/"}, "test%3Atry/%23then/%3Afalse%21/"},
		{"Complex path", args{path: "/test:try/#then/:false!/"}, "/test%3Atry/%23then/%3Afalse%21/"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := PathEscape(tt.args.path); got != tt.want {
				t.Errorf("PathEscape(%v) = %v, want %v", tt.args.path, got, tt.want)
			}
		})
	}
}
