//go:build !darwin

package main

func takeDrops(func(data []byte, x, y int, problem string)) {}
