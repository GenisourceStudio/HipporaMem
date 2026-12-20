package coreruntime
import("context";"errors";"log/slog";"net/http";"sync";"time";"hippora/internal/httpapi")
const credentialRegistryRefreshInterval=time.Second
// OpenHTTP validates the initial registry before opening storage, then refreshes
// immutable authorization snapshots for the lifetime of the Core HTTP runtime.
func OpenHTTP(ctx context.Context,databasePath,registryPath string,logger *slog.Logger)(http.Handler,func()error,error){
 return OpenHTTPWithOptions(ctx,databasePath,registryPath,logger,Options{})
}
// OpenHTTPWithOptions is OpenHTTP plus optional Core runtime features (e.g. a
// cross-encoder reranker). Options{} reproduces OpenHTTP exactly.
func OpenHTTPWithOptions(ctx context.Context,databasePath,registryPath string,logger *slog.Logger,options Options)(http.Handler,func()error,error){
 if logger==nil{logger=slog.Default()}
 authorizer,err:=httpapi.NewReloadingFileAuthorizer(registryPath);if err!=nil{return nil,nil,err}
 runtime,err:=OpenWithOptions(ctx,databasePath,options);if err!=nil{return nil,nil,err}
 runtimeCtx,cancel:=context.WithCancel(ctx);runtime.startBackgroundWorker(runtimeCtx);done:=make(chan struct{})
 go func(){defer close(done);if err:=authorizer.Run(runtimeCtx,credentialRegistryRefreshInterval,func(refreshErr error){if refreshErr!=nil{logger.Warn("credential registry refresh failed; Core HTTP authentication is disabled until a valid registry is loaded","error",refreshErr)}else{logger.Info("credential registry refreshed; Core HTTP authentication is available")}});err!=nil{logger.Error("credential registry refresh loop stopped","error",err)}}()
 handler:=httpapi.NewCore(runtime,authorizer,logger);var once sync.Once;var closeErr error
 closeRuntime:=func()error{once.Do(func(){cancel();<-done;closeErr=runtime.Close()});return closeErr}
 return handler,closeRuntime,nil
}
func ValidateHTTPConfig(enabled bool,addr,databasePath,registryPath string)error{if !enabled{return errors.New("Core HTTP runtime is disabled")};if addr==""||databasePath==""||registryPath==""{return errors.New("Core HTTP runtime requires addr, db_path, and credential_registry")};return nil}
