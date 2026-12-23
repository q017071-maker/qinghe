package main
import ("testing";"net";"net/http";"net/http/httptest";"context")
func TestLANAccess(t *testing.T){
 h:=restrictLAN(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){w.WriteHeader(204)}))
 for _,c:=range []struct{ip,path string; status int}{{"192.168.11.103","/accounts",204},{"192.168.11.104","/accounts",403},{"192.168.11.104","/api/accounts",403},{"192.168.11.104","/scan-login.html",204},{"192.168.12.104","/scan-login.html",403}}{
 r:=httptest.NewRequest("GET",c.path,nil);r.RemoteAddr=c.ip+":10000"
 r=r.WithContext(context.WithValue(r.Context(),http.LocalAddrContextKey,&net.TCPAddr{IP:net.ParseIP("192.168.11.103")}))
 w:=httptest.NewRecorder();h.ServeHTTP(w,r);if w.Code!=c.status{t.Fatal(c,w.Code)}
 }
}

func TestDeviceAccess(t *testing.T){
 h:=restrictLAN(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){w.WriteHeader(204)}))
 for _,c:=range []struct{method,path string; status int}{{"GET","/device.html?t=test",204},{"POST","/api/device/submit",204},{"GET","/api/device/poll/test",403},{"POST","/api/accounts/1/device-ticket",403},{"GET","/api/device/submit",403}}{
 r:=httptest.NewRequest(c.method,c.path,nil);r.RemoteAddr="192.168.11.104:12000"
 r=r.WithContext(context.WithValue(r.Context(),http.LocalAddrContextKey,&net.TCPAddr{IP:net.ParseIP("192.168.11.103")}))
 w:=httptest.NewRecorder();h.ServeHTTP(w,r);if w.Code!=c.status{t.Fatal(c,w.Code)}
 }
}
