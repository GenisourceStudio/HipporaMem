package coreruntime
import("context";"encoding/json";"io";"log/slog";"net/http";"net/http/httptest";"os";"path/filepath";"strings";"testing";"time";"hippora/internal/core/domain";"hippora/internal/httpapi")
func TestValidateHTTPConfigFailsClosed(t *testing.T){if err:=ValidateHTTPConfig(false,"127.0.0.1:8788","core.db","agents.json");err==nil{t.Fatal("disabled Core runtime must be rejected")};if err:=ValidateHTTPConfig(true,"127.0.0.1:8788","core.db","");err==nil{t.Fatal("missing credential registry must be rejected")};if err:=ValidateHTTPConfig(true,"127.0.0.1:8788","core.db","agents.json");err!=nil{t.Fatalf("valid config rejected: %v",err)}}
func TestOpenHTTPValidatesRegistryBeforeOpeningDatabase(t *testing.T){root:=t.TempDir();db:=filepath.Join(root,"must-not-exist.db");_,_,err:=OpenHTTP(context.Background(),db,filepath.Join(root,"missing.json"),slog.Default());if err==nil{t.Fatal("missing registry must abort startup")};if _,e:=os.Stat(db);!os.IsNotExist(e){t.Fatalf("database unexpectedly opened: %v",e)}}
func TestOpenHTTPRequiresBearerAndAppliesCredentialScopes(t *testing.T){
 root:=t.TempDir();dir:=filepath.Join(root,"credentials");if err:=os.Mkdir(dir,0700);err!=nil{t.Fatal(err)};registry:=filepath.Join(dir,"agents.json")
 personal:=domain.Scope{Type:domain.ScopePersonal};project:=domain.Scope{Type:domain.ScopeProject,ID:"project-a"}
 token,err:=httpapi.ProvisionCredential(registry,"integration-agent",[]domain.Scope{personal},[]domain.Scope{personal});if err!=nil{t.Fatal(err)}
 projectToken,err:=httpapi.ProvisionCredential(registry,"project-agent",[]domain.Scope{project},nil);if err!=nil{t.Fatal(err)}
 handler,closeRuntime,err:=OpenHTTP(context.Background(),filepath.Join(root,"core.db"),registry,slog.Default());if err!=nil{t.Fatal(err)};defer closeRuntime()
 request:=httptest.NewRequest(http.MethodPost,"/api/v2/recall",strings.NewReader(`{"query":"test"}`));response:=httptest.NewRecorder();handler.ServeHTTP(response,request);if response.Code!=401{t.Fatalf("missing token status=%d",response.Code)}
 request=httptest.NewRequest(http.MethodPost,"/api/v2/recall",strings.NewReader(`{"query":"test"}`));request.Header.Set("Authorization","Bearer invalid-token");response=httptest.NewRecorder();handler.ServeHTTP(response,request);if response.Code!=401{t.Fatalf("invalid token status=%d",response.Code)}
 request=httptest.NewRequest(http.MethodPost,"/api/v2/recall",strings.NewReader(`{"query":"test"}`));request.Header.Set("Authorization","Bearer "+token);response=httptest.NewRecorder();handler.ServeHTTP(response,request);if response.Code!=200{t.Fatalf("valid token status=%d body=%s",response.Code,response.Body.String())}
 create:=httptest.NewRequest(http.MethodPost,"/api/v2/memories",strings.NewReader(`{"type":"fact","content":"personal scope isolation marker","scope":{"type":"personal"},"importance":0.5,"confidence":1}`));create.Header.Set("Authorization","Bearer "+token);create.Header.Set("Idempotency-Key","create-personal-isolation-marker");created:=httptest.NewRecorder();handler.ServeHTTP(created,create);if created.Code!=201{t.Fatalf("create status=%d body=%s",created.Code,created.Body.String())}
 recall:=httptest.NewRequest(http.MethodPost,"/api/v2/recall",strings.NewReader(`{"query":"personal scope isolation marker"}`));recall.Header.Set("Authorization","Bearer "+projectToken);got:=httptest.NewRecorder();handler.ServeHTTP(got,recall);if got.Code!=200{t.Fatalf("project recall status=%d body=%s",got.Code,got.Body.String())}
 var body struct{Items []json.RawMessage};if err:=json.Unmarshal(got.Body.Bytes(),&body);err!=nil{t.Fatal(err)};if len(body.Items)!=0{t.Fatalf("project credential retrieved %d personal memories",len(body.Items))}
 if err:=closeRuntime();err!=nil{t.Fatal(err)}
}
func TestOpenHTTPRefreshesCredentialsWithoutRestartAndFailsClosed(t *testing.T){
 root:=t.TempDir();dir:=filepath.Join(root,"credentials");if err:=os.Mkdir(dir,0700);err!=nil{t.Fatal(err)};registry:=filepath.Join(dir,"agents.json")
 old,err:=httpapi.ProvisionCredential(registry,"runtime-agent",[]domain.Scope{{Type:domain.ScopePersonal}},nil);if err!=nil{t.Fatal(err)}
 handler,closeRuntime,err:=OpenHTTP(context.Background(),filepath.Join(root,"core.db"),registry,slog.New(slog.NewTextHandler(io.Discard,nil)));if err!=nil{t.Fatal(err)};defer closeRuntime()
 status:=func(token string)int{r:=httptest.NewRequest(http.MethodPost,"/api/v2/recall",strings.NewReader(`{"query":"runtime refresh"}`));r.Header.Set("Authorization","Bearer "+token);w:=httptest.NewRecorder();handler.ServeHTTP(w,r);return w.Code}
 if got:=status(old);got!=200{t.Fatalf("initial token status=%d",got)}
 next,err:=httpapi.RotateCredential(registry,"runtime-agent");if err!=nil{t.Fatal(err)}
 waitStatus(t,func()int{return status(old)},401);if got:=status(next);got!=200{t.Fatalf("rotated token status=%d",got)}
 if err:=os.WriteFile(registry,[]byte("{invalid"),0600);err!=nil{t.Fatal(err)}
 waitStatus(t,func()int{return status(next)},401)
 if err:=os.Remove(registry);err!=nil{t.Fatal(err)}
 recovered,err:=httpapi.ProvisionCredential(registry,"runtime-agent",[]domain.Scope{{Type:domain.ScopePersonal}},nil);if err!=nil{t.Fatal(err)}
 waitStatus(t,func()int{return status(recovered)},200)
}
func waitStatus(t *testing.T,fn func()int,want int){t.Helper();deadline:=time.Now().Add(3*time.Second);last:=0;for time.Now().Before(deadline){last=fn();if last==want{return};time.Sleep(10*time.Millisecond)};t.Fatalf("status did not converge to %d; last=%d",want,last)}
