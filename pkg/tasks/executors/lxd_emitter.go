/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package agenttasks

import (
	"fmt"
	"io"
	"reflect"

	lxdc_base "github.com/MottainaiCI/lxd-compose/pkg/executor/base"
)

// We don't use host commands
func (l *LxdExecutor) GetHostWriterStdout() io.WriteCloser  { return nil }
func (l *LxdExecutor) GetHostWriterStderr() io.WriteCloser  { return nil }
func (l *LxdExecutor) SetHostWriterStdout(w io.WriteCloser) {}
func (l *LxdExecutor) SetHostWriterStderr(w io.WriteCloser) {}

func (l *LxdExecutor) GetLxdWriterStdout() io.WriteCloser  { return l }
func (l *LxdExecutor) GetLxdWriterStderr() io.WriteCloser  { return l }
func (l *LxdExecutor) SetLxdWriterStdout(w io.WriteCloser) {}
func (l *LxdExecutor) SetLxdWriterStderr(w io.WriteCloser) {}

func (l *LxdExecutor) msg2Str(args ...interface{}) string {
	ans := ""
	for idx, m := range args {
		if idx > 0 {
			ans += " "
		}
		// TODO: Investigate on this
		if reflect.TypeOf(m).Kind() == reflect.Slice {
			ans += fmt.Sprintf("%v", m.([]interface{})[0])
		} else {
			ans += fmt.Sprintf("%v", m)
		}
	}

	return ans
}

// I don't need debug/info log from lxd-compose
func (l *LxdExecutor) DebugLog(color bool, args ...interface{}) {
	l.Report(l.msg2Str(args))
}
func (l *LxdExecutor) InfoLog(color bool, args ...interface{}) {}

func (l *LxdExecutor) WarnLog(color bool, args ...interface{}) {
	l.Report(l.msg2Str(args))
}

func (l *LxdExecutor) ErrorLog(color bool, args ...interface{}) {
	l.Report(l.msg2Str(args))
}

func (l *LxdExecutor) Emits(eType lxdc_base.LxdCExecutorEvent, data map[string]interface{}) {}
