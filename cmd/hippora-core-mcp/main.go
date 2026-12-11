// Command hippora-core-mcp exposes the canonical Core API over MCP stdio.
// It shares the Core database and credential registry with hippora-core.
package main

import (
	"context"
	"flag"
	"log/slog"
	"os"

	"hippora/internal/coreruntime"
	"hippora/internal/config"
	"hippora/internal/httpapi"
	"hippora/internal/mcp"
)

func main() {
	configPath:=flag.String("config","","path to config file (default: HIPPORA_CONFIG or ~/.hippora/config.yaml)")
	flag.Parse()
	logger:=slog.New(slog.NewTextHandler(os.Stderr,nil))
	cfg,usedPath,err:=config.Load(*configPath)
	if err!=nil {logger.Error("load config","error",err);os.Exit(1)}
	if err:=coreruntime.ValidateHTTPConfig(cfg.CoreServer.Enabled,cfg.CoreServer.Addr,cfg.CoreServer.DBPath,cfg.CoreServer.CredentialRegistryPath);err!=nil {
		logger.Error("Core MCP requires an enabled and complete core_server configuration","error",err);os.Exit(1)
	}
	token:=os.Getenv("HIPPORA_AGENT_TOKEN")
	if token=="" {logger.Error("HIPPORA_AGENT_TOKEN is required; pass credentials through the environment, never command-line arguments");os.Exit(1)}
	authorizer,err:=httpapi.LoadFileAuthorizer(cfg.CoreServer.CredentialRegistryPath)
	if err!=nil {logger.Error("load Agent credential registry","error",err);os.Exit(1)}
	runtime,err:=coreruntime.Open(context.Background(),cfg.CoreServer.DBPath)
	if err!=nil {logger.Error("open Core runtime","error",err);os.Exit(1)}
	defer func(){if err:=runtime.Close();err!=nil{logger.Error("close Core runtime","error",err)}}()
	logger.Info("Core MCP ready on stdio","config",usedPath)
	server:=mcp.NewCore(runtime,authorizer,token,os.Stdin,os.Stdout)
	if err:=server.Serve(context.Background());err!=nil {logger.Error("serve Core MCP","error",err);os.Exit(1)}
}
