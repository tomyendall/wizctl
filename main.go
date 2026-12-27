package main

import (
 "crypto/sha1"
 "encoding/base64"
 "encoding/json"
 "embed"
 "fmt"
 "io"
 "log"
 "net"
 "net/http"
 "os"
 "path/filepath"
 "sort"
 "strconv"
 "strings"
 "sync"
 "time"
)

//go:embed web/index.html
var assets embed.FS

type BulbInfo struct { IP string `json:"ip"`; MAC *string `json:"mac"`; Name string `json:"name"` }
type BulbState struct {
 IP string `json:"ip"`; On bool `json:"on"`; Brightness int `json:"brightness"`; Mode string `json:"mode"`
 RGB *[3]int `json:"rgb"`; Kelvin *int `json:"kelvin"`; SceneID *int `json:"sceneId"`; SceneName *string `json:"sceneName"`
 Speed *int `json:"speed"`; Reachable bool `json:"reachable"`; RSSI *int `json:"rssi"`; Message *string `json:"message"`
}
type Scene struct { ID int `json:"id"`; Name string `json:"name"`; Dynamic bool `json:"dynamic"` }
type App struct { mu sync.Mutex; bulbs map[string]BulbInfo; file,broadcast string }
var sceneList=[]Scene{{1,"Ocean",true},{2,"Romance",true},{3,"Sunset",true},{4,"Party",true},{5,"Fireplace",true},{6,"Cozy",true},{7,"Forest",true},{8,"Pastel Colors",true},{9,"Wake-up",true},{10,"Bedtime",true},{11,"Warm White",false},{12,"Daylight",false},{13,"Cool White",false},{14,"Night Light",false},{15,"Focus",false},{16,"Relax",false},{17,"True Colors",false},{18,"TV Time",false},{19,"Plantgrowth",false},{20,"Spring",true},{21,"Summer",true},{22,"Fall",true},{23,"Deep Dive",true},{24,"Jungle",true},{25,"Mojito",true},{26,"Club",true},{27,"Christmas",true},{28,"Halloween",true},{29,"Candlelight",true},{30,"Golden White",false},{31,"Pulse",true},{32,"Steampunk",true},{33,"Diwali",true},{34,"White",false},{35,"Alarm",true},{36,"Rhythm",true},{37,"Party 2",true},{38,"Romance 2",true},{39,"Fireworks",true},{40,"Soft White",false}}
func ptr[T any](v T)*T{return &v}
func validIP(s string)bool{p:=net.ParseIP(s);return p!=nil&&p.To4()!=nil}
func exchange(ip string, payload any, timeout time.Duration)(map[string]any,error){
 c,e:=net.DialTimeout("udp4",net.JoinHostPort(ip,"38899"),timeout);if e!=nil{return nil,e};defer c.Close();_ = c.SetDeadline(time.Now().Add(timeout))
 b,e:=json.Marshal(payload);if e!=nil{return nil,e};if _,e=c.Write(b);e!=nil{return nil,e}
 buf:=make([]byte,8192);n,e:=c.Read(buf);if e!=nil{return nil,e};var v map[string]any;e=json.Unmarshal(buf[:n],&v);return v,e
}
func obj(v any)map[string]any{m,_:=v.(map[string]any);return m}
func integer(v any)(int,bool){f,ok:=v.(float64);return int(f),ok}
func newApp()*App{f:=os.Getenv("WIZ_BULB_FILE");if f==""{f="/var/lib/wizctl/bulb.json"};bc:=os.Getenv("WIZ_BROADCAST_ADDR");if bc==""{bc="255.255.255.255"};a:=&App{bulbs:map[string]BulbInfo{},file:f,broadcast:bc};b,e:=os.ReadFile(f);if e==nil{var list []BulbInfo;if json.Unmarshal(b,&list)==nil{for _,x:=range list{if validIP(x.IP){if x.Name==""{x.Name=x.IP};a.bulbs[x.IP]=x}}}};return a}
func(a *App)save(){a.mu.Lock();defer a.mu.Unlock();list:=make([]BulbInfo,0,len(a.bulbs));for _,b:=range a.bulbs{list=append(list,b)};sort.Slice(list,func(i,j int)bool{return list[i].IP<list[j].IP});b,_:=json.MarshalIndent(list,"","  ");if os.MkdirAll(filepath.Dir(a.file),0750)==nil{tmp:=a.file+".tmp";if os.WriteFile(tmp,append(b,'\n'),0640)==nil{_ = os.Rename(tmp,a.file)}}}
func(a *App)list()[]BulbInfo{a.mu.Lock();defer a.mu.Unlock();v:=make([]BulbInfo,0,len(a.bulbs));for _,b:=range a.bulbs{v=append(v,b)};sort.Slice(v,func(i,j int)bool{return v[i].IP<v[j].IP});return v}
func(a *App)add(ip string)(BulbInfo,error){if !validIP(ip){return BulbInfo{},fmt.Errorf("enter a valid IPv4 address")};s:=a.state(ip);if !s.Reachable{return BulbInfo{},fmt.Errorf("no response from %s — check the IP and that the bulb is powered on",ip)};b:=BulbInfo{IP:ip,Name:ip};a.mu.Lock();a.bulbs[ip]=b;a.mu.Unlock();a.save();return b,nil}
func(a *App)discover(force bool)[]BulbInfo{
 if !force&&len(a.list())>0{return a.list()}
 addr,e:=net.ResolveUDPAddr("udp4",net.JoinHostPort(a.broadcast,"38899"));if e==nil{c,er:=net.ListenUDP("udp4",&net.UDPAddr{IP:net.IPv4zero});if er==nil{_ = c.SetDeadline(time.Now().Add(1200*time.Millisecond));_,_=c.WriteToUDP([]byte(`{"method":"getPilot","params":{}}`),addr);buf:=make([]byte,8192);for{n,from,er:=c.ReadFromUDP(buf);if er!=nil{break};ip:=from.IP.String();if !validIP(ip){continue};var v map[string]any;if json.Unmarshal(buf[:n],&v)!=nil{continue};name:=ip;if s,ok:=obj(v["result"])["moduleName"].(string);ok&&s!=""{name=s};a.mu.Lock();if _,ok:=a.bulbs[ip];!ok{a.bulbs[ip]=BulbInfo{IP:ip,Name:name}};a.mu.Unlock()};c.Close()}}
 return a.list()
}
func(a *App)state(ip string)BulbState{
 s:=BulbState{IP:ip,Mode:"unknown"};v,e:=exchange(ip,map[string]any{"method":"getPilot","params":map[string]any{}},2500*time.Millisecond);if e!=nil{s.Message=ptr("Bulb did not respond — check power and network.");return s};r:=obj(v["result"]);s.Reachable=true;s.On,_=r["state"].(bool);s.Brightness,_=integer(r["dimming"]);s.On=s.On&&s.Brightness>0
 if x,ok:=integer(r["r"]);ok{y,_:=integer(r["g"]);z,_:=integer(r["b"]);s.RGB=ptr([3]int{x,y,z});if x+y+z>0{s.Mode="color"}}
 if x,ok:=integer(r["temp"]);ok{s.Kelvin=ptr(x);if s.Mode=="unknown"{s.Mode="temp"}}
 if x,ok:=integer(r["sceneId"]);ok{s.SceneID=ptr(x);s.Mode="scene";for _,sc:=range sceneList{if sc.ID==x{s.SceneName=ptr(sc.Name)}}}
 if x,ok:=integer(r["speed"]);ok{s.Speed=ptr(x)};if x,ok:=integer(r["rssi"]);ok{s.RSSI=ptr(x)};if s.Mode=="unknown"&&s.On{s.Mode="temp"};return s
}
func(a *App)send(ip string,p map[string]any)error{if !validIP(ip){return fmt.Errorf("invalid IP address")};_,e:=exchange(ip,map[string]any{"method":"setPilot","params":p},3*time.Second);return e}
func jsonOut(w http.ResponseWriter,v any){w.Header().Set("Content-Type","application/json");_ = json.NewEncoder(w).Encode(v)}
func decode(w http.ResponseWriter,r *http.Request,v any)bool{r.Body=http.MaxBytesReader(w,r.Body,1<<20);if e:=json.NewDecoder(r.Body).Decode(v);e!=nil{http.Error(w,e.Error(),400);return false};return true}
func(a *App)handler()http.Handler{
 mux:=http.NewServeMux()
 mux.HandleFunc("/api/bulbs",func(w http.ResponseWriter,r *http.Request){jsonOut(w,a.discover(false))})
 mux.HandleFunc("/api/bulbs/rescan",func(w http.ResponseWriter,r *http.Request){jsonOut(w,a.discover(true))})
 mux.HandleFunc("/api/bulbs/add",func(w http.ResponseWriter,r *http.Request){var b struct{IP string `json:"ip"`};if !decode(w,r,&b){return};x,e:=a.add(b.IP);if e!=nil{http.Error(w,e.Error(),502);return};jsonOut(w,x)})
 mux.HandleFunc("/api/scenes",func(w http.ResponseWriter,r *http.Request){jsonOut(w,sceneList)})
 mux.HandleFunc("/api/bulbs/",func(w http.ResponseWriter,r *http.Request){
  p:=strings.Split(strings.Trim(strings.TrimPrefix(r.URL.Path,"/api/bulbs/"),"/"),"/");if len(p)!=2||!validIP(p[0]){http.NotFound(w,r);return};ip,action:=p[0],p[1]
  if action=="state"{jsonOut(w,a.state(ip));return};var v map[string]any
  switch action{
  case "power":var b struct{On bool `json:"on"`};if !decode(w,r,&b){return};v=map[string]any{"state":b.On}
  case "brightness":var b struct{Brightness int `json:"brightness"`};if !decode(w,r,&b){return};if b.Brightness<0||b.Brightness>100{http.Error(w,"brightness must be 0-100",400);return};v=map[string]any{"state":b.Brightness>0,"dimming":b.Brightness}
  case "color":var b struct{R int `json:"r"`;G int `json:"g"`;B int `json:"b"`};if !decode(w,r,&b){return};v=map[string]any{"state":true,"r":b.R,"g":b.G,"b":b.B}
  case "temp":var b struct{Kelvin int `json:"kelvin"`};if !decode(w,r,&b){return};if b.Kelvin<2200||b.Kelvin>6500{http.Error(w,"temperature must be 2200-6500K",400);return};v=map[string]any{"state":true,"temp":b.Kelvin}
  case "scene":var b struct{SceneID int `json:"sceneId"`;Speed *int `json:"speed"`};if !decode(w,r,&b){return};v=map[string]any{"state":true,"sceneId":b.SceneID};if b.Speed!=nil{v["speed"]=*b.Speed}
  default:http.NotFound(w,r);return}
  if e:=a.send(ip,v);e!=nil{log.Printf("WiZ command %s %s: %v",ip,action,e)};time.Sleep(100*time.Millisecond);jsonOut(w,a.state(ip))
 })
 mux.HandleFunc("/ws/bulbs/",func(w http.ResponseWriter,r *http.Request){ip:=strings.TrimPrefix(r.URL.Path,"/ws/bulbs/");if !validIP(ip){http.Error(w,"invalid IP",400);return};websocket(w,r,func(send func(any)error){t:=time.NewTicker(2*time.Second);defer t.Stop();last:="";for{v:=a.state(ip);b,_:=json.Marshal(v);if string(b)!=last{if send(v)!=nil{return};last=string(b)};select{case<-t.C:case<-r.Context().Done():return}}})})
 mux.HandleFunc("/",func(w http.ResponseWriter,r *http.Request){b,e:=assets.ReadFile("web/index.html");if e!=nil{http.Error(w,"UI unavailable",500);return};w.Header().Set("Content-Type","text/html; charset=utf-8");_,_=w.Write(b)})
 return mux
}
func websocket(w http.ResponseWriter,r *http.Request,run func(func(any)error)){
 if !strings.EqualFold(r.Header.Get("Upgrade"),"websocket"){http.Error(w,"websocket upgrade required",400);return};key:=r.Header.Get("Sec-WebSocket-Key");h,ok:=w.(http.Hijacker);if !ok||key==""{http.Error(w,"websocket unavailable",500);return};c,rw,e:=h.Hijack();if e!=nil{return};sum:=sha1.Sum([]byte(key+"258EAFA5-E914-47DA-95CA-C5AB0DC85B11"));_,_=fmt.Fprintf(rw,"HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: %s\r\n\r\n",base64.StdEncoding.EncodeToString(sum[:]));_=rw.Flush()
 var mu sync.Mutex;send:=func(v any)error{b,e:=json.Marshal(v);if e!=nil{return e};mu.Lock();defer mu.Unlock();n:=len(b);head:=[]byte{0x81};if n<126{head=append(head,byte(n))}else{head=append(head,126,byte(n>>8),byte(n))};if _,e=c.Write(head);e!=nil{return e};_,e=c.Write(b);return e}
 go func(){defer c.Close();run(send)}();_,_=io.Copy(io.Discard,c)
}
func main(){a:=newApp();for _,b:=range a.list(){go a.state(b.IP)};host:=os.Getenv("WIZCTL_ADDR");if host==""{host="0.0.0.0"};port:=os.Getenv("WIZCTL_PORT");if port==""{port="8080"};srv:=&http.Server{Addr:net.JoinHostPort(host,port),Handler:a.handler(),ReadHeaderTimeout:5*time.Second};log.Printf("wizctl listening on %s",srv.Addr);log.Fatal(srv.ListenAndServe())}
