/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package agenttasks

type Executor interface {
	Play(string) (int, error)
	Setup(string) error
	Clean() error
	Fail(string)
	Success(int)
	ExitStatus(int)
	Report(...interface{})
	ReportRaw(...interface{})
	Close() error
}
