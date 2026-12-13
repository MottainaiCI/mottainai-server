/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package common

import (
	"fmt"
	"os"
	"os/user"
	"strings"

	event "github.com/MottainaiCI/mottainai-server/pkg/event"

	cobra "github.com/spf13/cobra"
	v "github.com/spf13/viper"
)

func PrintBuff(buff []byte) {
	data := string(buff)
	data = strings.TrimSpace(data)
	if len(data) > 0 {
		fmt.Println(data)
	}
}

func CheckError(err error) {
	if err != nil {
		panic(err)
	}
}

func GetHomeDir() string {
	u, _ := user.Current()
	ans := u.HomeDir
	if os.Getenv("HOME") != "" {
		ans = os.Getenv("HOME")
	}
	return ans
}

func PrintResponse(resp event.APIResponse) {
	if len(resp.Error) > 0 {
		fmt.Println("ERROR:")
		fmt.Println(resp.Error)
	}
	if len(resp.Data) > 0 {
		fmt.Println("DATA:")
		fmt.Println(resp.Data)
	}
	if len(resp.Processed) > 0 {
		fmt.Println("Processed: " + resp.Processed)
	}
	if len(resp.Status) > 0 {
		fmt.Println("Status: " + resp.Status)
	}
	if len(resp.ObjType) > 0 {
		fmt.Println("ObjType: " + resp.ObjType)
	}
	if len(resp.Event) > 0 {
		fmt.Println("Event: " + resp.Event)
	}
	if len(resp.ID) > 0 {
		fmt.Println("ID: " + resp.ID)
	}
}

// TODO: pass settings in input.
func BuildCmdArgs(cmd *cobra.Command, msg string) string {
	var ans string = "mottainai-cli "

	if cmd == nil {
		panic("Invalid command")
	}

	if cmd.Flag("master").Changed {
		ans += "--master " + v.GetString("master") + " "
	}
	if v.GetString("profile") != "" {
		ans += "--profile " + v.GetString("profile") + " "
	}

	ans += msg

	return ans
}
