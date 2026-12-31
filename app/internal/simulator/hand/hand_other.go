//go:build !darwin || !cgo

package hand

import "fmt"

// Run says that there are none here.
func Run(string, string) int { fmt.Println("error only a Mac has these"); return 1 }
