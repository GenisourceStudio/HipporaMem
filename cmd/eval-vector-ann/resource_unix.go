//go:build darwin || linux

package main

import (
	"runtime"
	"syscall"
)

func processMaxRSSBytes()(uint64,bool){
	var usage syscall.Rusage
	if err:=syscall.Getrusage(syscall.RUSAGE_SELF,&usage);err!=nil{return 0,false}
	value:=uint64(usage.Maxrss)
	if runtime.GOOS=="linux"{value*=1024}
	return value,true
}
