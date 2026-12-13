/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package agenttasks_test

import (
	. "github.com/MottainaiCI/mottainai-server/pkg/tasks"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	. "github.com/MottainaiCI/mottainai-server/pkg/tasks/executors"
)

var _ = Describe("Instruction", func() {
	i := NewDefaultInstruction([]string{"/bin/bash", "-c"}, []string{"echo 'bar'", "echo 'foo'"})

	Describe("DefaultInstruction ToScript()", func() {
		Context("Converts them to one string", func() {
			It("simply joins them", func() {
				Expect(i.ToScript()).Should(Equal("echo 'bar' && echo 'foo'"))
			})
		})
		Context("empty script", func() {
			It("returns empty", func() {
				Expect(NewDefaultInstruction([]string{}, []string{}).ToScript()).Should(Equal(""))
			})
		})
		Context("MountList()", func() {
			i.SetMounts([]string{"foo"})
			i.AddMount("test")
			It("adds the mount as-is", func() {
				Expect(i.MountsList()[0]).Should(Equal("foo"))
				Expect(i.MountsList()[1]).Should(Equal("test"))
			})
		})
	})

	Describe("NewDebugInstruction", func() {
		instruction := NewDebugInstruction([]string{"echo 'bar'", "echo 'foo'"}, "pwd;ls -liah;")

		Context("ToScript() Converts them to one string", func() {
			It("simply joins them", func() {
				Expect(instruction.ToScript()).Should(Equal("pwd;ls -liah;echo 'bar' && echo 'foo'"))
			})
		})
		Context("CommandList()", func() {
			It("return all the commands", func() {
				Expect(instruction.CommandList()).Should(Equal([]string{"pwd;ls -liah;echo 'bar' && echo 'foo'"}))
			})
		})

		Context("MountList()", func() {
			instruction.SetMounts([]string{"foo"})
			instruction.AddMount("test")
			It("adds the mount as-is", func() {
				Expect(instruction.MountsList()[0]).Should(Equal("foo"))
				Expect(instruction.MountsList()[1]).Should(Equal("test"))
			})
		})
	})

	Describe("NewBashInstruction", func() {
		instruction := NewBashInstruction([]string{"echo 'bar'", "echo 'foo'"})

		Context("ToScript() Converts them to one string", func() {
			It("simply joins them", func() {
				Expect(instruction.ToScript()).Should(Equal("-c && echo 'bar' && echo 'foo'"))
			})
		})
		Context("CommandList()", func() {
			It("return all the commands", func() {
				Expect(instruction.CommandList()).Should(Equal([]string{"-c", "echo 'bar'", "echo 'foo'"}))
			})
		})

		Context("MountList()", func() {
			instruction.SetMounts([]string{"foo"})
			instruction.AddMount("test")
			It("adds the mount as-is", func() {
				Expect(instruction.MountsList()[0]).Should(Equal("foo"))
				Expect(instruction.MountsList()[1]).Should(Equal("test"))
			})
		})

		Context("EntrypointList()", func() {
			It("return entropoints", func() {
				Expect(instruction.EntrypointList()).Should(Equal([]string{"/bin/bash", "-c"}))
			})
		})
	})

	Describe("NewInstructionFromTask", func() {
		instruction := NewInstructionFromTask(Task{
			Script: []string{"echo 'bar'", "echo 'foo'"}, Binds: []string{"test:foo"},
		})

		Context("ToScript() Converts them to one string", func() {
			It("simply joins them", func() {
				Expect(instruction.ToScript()).Should(Equal("pwd;ls -liah;echo 'bar' && echo 'foo'"))
			})
		})
		Context("CommandList()", func() {
			It("return all the commands", func() {
				Expect(instruction.CommandList()).Should(Equal([]string{"pwd;ls -liah;echo 'bar' && echo 'foo'"}))
			})
		})

		Context("MountList()", func() {
			It("adds the mount as-is", func() {
				Expect(instruction.MountsList()[0]).Should(Equal("test:foo"))

				instruction.SetMounts([]string{"foo"})
				instruction.AddMount("test")
				Expect(instruction.MountsList()[0]).Should(Equal("foo"))
				Expect(instruction.MountsList()[1]).Should(Equal("test"))
			})
		})

		Context("EntrypointList()", func() {
			It("return entropoints", func() {
				Expect(instruction.EntrypointList()).Should(Equal([]string{"/bin/bash", "-c"}))
			})
		})
	})

	Describe("NewInstructionForLxd", func() {
		instruction := NewInstructionFromTaskWithDebug(
			Task{
				Script: []string{"echo 'bar'", "echo 'foo'"},
			},
			"pwd && ls -liah &&")

		Context("EnvsMap()", func() {
			expectedMap := make(map[string]string)
			expectedMap["LC_ALL"] = "en_US.UTF-8"

			It("return a map with LC_ALL", func() {
				Expect(instruction.EnvironmentMap()).Should(Equal(expectedMap))
			})
		})

		Context("CommandList()", func() {
			It("return all the commands", func() {
				Expect(instruction.CommandList()).Should(Equal([]string{"pwd && ls -liah && echo 'bar' && echo 'foo'"}))
			})
		})

		Context("ExecutionCommandList()", func() {
			It("return all entropoint and commands", func() {
				Expect(instruction.ExecutionCommandList()).Should(
					Equal([]string{"/bin/bash", "-c", "pwd && ls -liah && echo 'bar' && echo 'foo'"}))
			})
		})

		Context("EntrypointList()", func() {
			It("return entropoints", func() {
				Expect(instruction.EntrypointList()).Should(Equal([]string{"/bin/bash", "-c"}))
			})
		})
	})

})
