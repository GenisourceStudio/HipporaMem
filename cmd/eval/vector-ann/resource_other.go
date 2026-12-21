//go:build !darwin && !linux

package main

func processMaxRSSBytes()(uint64,bool){return 0,false}
