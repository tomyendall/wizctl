package main
import("encoding/json";"testing")
func TestValidIPv4(t *testing.T){for _,ip:=range []string{"192.168.1.10","10.0.0.2"}{if !validIP(ip){t.Errorf("expected valid IPv4: %s",ip)}};for _,ip:=range []string{"","localhost","::1","999.1.1.1","192.168.1"}{if validIP(ip){t.Errorf("expected invalid IPv4: %s",ip)}}}
func TestJSONFieldNames(t *testing.T){b,e:=json.Marshal(BulbState{IP:"192.168.1.2",Mode:"temp",Reachable:true});if e!=nil{t.Fatal(e)};var got map[string]any;if e=json.Unmarshal(b,&got);e!=nil{t.Fatal(e)};for _,k:=range []string{"ip","on","brightness","mode","rgb","kelvin","sceneId","sceneName","speed","reachable","rssi","message"}{if _,ok:=got[k];!ok{t.Errorf("missing JSON field %q",k)}}}
func TestSceneIDsUnique(t *testing.T){seen:=map[int]bool{};for _,s:=range sceneList{if seen[s.ID]{t.Errorf("duplicate scene ID %d",s.ID)};seen[s.ID]=true;if s.Name==""{t.Errorf("scene %d has empty name",s.ID)}}}
