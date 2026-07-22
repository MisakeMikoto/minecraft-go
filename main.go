package main

import (
	"fmt"
	"math"
	"os"
	"os/signal"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"golang.org/x/term"
)

type Color [3]int

func rgb(r, g, b int) Color { return Color{r, g, b} }
func shade(c Color, k float64) Color {
	return rgb(min(255, int(float64(c[0])*k)), min(255, int(float64(c[1])*k)), min(255, int(float64(c[2])*k)))
}
func mix(a, b Color, t float64) Color {
	return rgb(int(float64(a[0])+float64(b[0]-a[0])*t), int(float64(a[1])+float64(b[1]-a[1])*t), int(float64(a[2])+float64(b[2]-a[2])*t))
}

type Block struct {
	name              string
	top, side, bottom Color
	solid             bool
}

const (
	AIR = iota
	GRASS
	DIRT
	STONE
	WOOD
	LEAVES
	SAND
	WATER
	PLANKS
	GLOWSTONE
)

var blocks = []Block{
	{"Air", rgb(0, 0, 0), rgb(0, 0, 0), rgb(0, 0, 0), false},
	{"Grass", rgb(96, 172, 66), rgb(122, 92, 58), rgb(122, 92, 58), true},
	{"Dirt", rgb(134, 96, 58), rgb(134, 96, 58), rgb(134, 96, 58), true},
	{"Stone", rgb(128, 128, 132), rgb(120, 120, 124), rgb(112, 112, 116), true},
	{"Wood", rgb(160, 130, 70), rgb(110, 82, 44), rgb(160, 130, 70), true},
	{"Leaves", rgb(58, 132, 52), rgb(48, 116, 44), rgb(40, 100, 38), true},
	{"Sand", rgb(220, 205, 152), rgb(214, 198, 144), rgb(208, 192, 138), true},
	{"Water", rgb(58, 108, 200), rgb(52, 100, 190), rgb(46, 92, 180), true},
	{"Planks", rgb(186, 152, 96), rgb(178, 144, 90), rgb(170, 138, 86), true},
	{"Glowstone", rgb(250, 224, 120), rgb(240, 210, 96), rgb(230, 200, 90), true},
}

func isSolid(id int) bool { return id != AIR && id >= 0 && id < len(blocks) && blocks[id].solid }

type Face int

const (
	Top Face = iota
	Bottom
	North
	South
	East
	West
)

func faceColor(id int, face Face) Color {
	if face == Top { return blocks[id].top }
	if face == Bottom { return blocks[id].bottom }
	return blocks[id].side
}
func faceShade(face Face) float64 {
	switch face {
	case Bottom: return .5
	case North, South: return .8
	case East, West: return .65
	default: return 1
	}
}

type Vec3 struct{ x, y, z float64 }
func vec(x, y, z float64) Vec3 { return Vec3{x, y, z} }
func add(a, b Vec3) Vec3 { return vec(a.x+b.x, a.y+b.y, a.z+b.z) }
func scale(a Vec3, s float64) Vec3 { return vec(a.x*s, a.y*s, a.z*s) }
func dot(a, b Vec3) float64 { return a.x*b.x + a.y*b.y + a.z*b.z }
func normalize(a Vec3) Vec3 { l := math.Sqrt(dot(a,a)); if l == 0 { l = 1 }; return scale(a, 1/l) }
func clamp(v, lo, hi float64) float64 { return math.Max(lo, math.Min(hi, v)) }
func lerp(a, b, t float64) float64 { return a + (b-a)*t }
func forwardFromAngles(yaw, pitch float64) Vec3 { cp := math.Cos(pitch); return normalize(vec(math.Sin(yaw)*cp, math.Sin(pitch), math.Cos(yaw)*cp)) }
func rightFromYaw(yaw float64) Vec3 { return normalize(vec(math.Cos(yaw), 0, -math.Sin(yaw))) }
func cross(a, b Vec3) Vec3 { return vec(a.y*b.z-a.z*b.y, a.z*b.x-a.x*b.z, a.x*b.y-a.y*b.x) }

type World struct { SX, SY, SZ, seaLevel int; data []byte }

func newWorld(sx, sy, sz, seed int) *World {
	w := &World{SX:sx, SY:sy, SZ:sz, seaLevel:int(math.Floor(float64(sy)*.42)), data:make([]byte,sx*sy*sz)}
	w.generate(seed); return w
}
func (w *World) idx(x,y,z int) int { return (y*w.SZ+z)*w.SX+x }
func (w *World) inBounds(x,y,z int) bool { return x>=0 && y>=0 && z>=0 && x<w.SX && y<w.SY && z<w.SZ }
func (w *World) get(x,y,z int) int { if !w.inBounds(x,y,z) { return AIR }; return int(w.data[w.idx(x,y,z)]) }
func (w *World) set(x,y,z,id int) { if w.inBounds(x,y,z) { w.data[w.idx(x,y,z)] = byte(id) } }

func hash(x,z,seed int) float64 {
	h := uint32(x)*374761393 + uint32(z)*668265263 + uint32(seed)*2246822519
	h = (h ^ h>>13) * 1274126177
	h ^= h>>16
	return float64(h)/4294967296
}
func smoothNoise(x,z float64, seed int) float64 {
	xi, zi := int(math.Floor(x)), int(math.Floor(z)); xf, zf := x-float64(xi), z-float64(zi)
	sx, sz := xf*xf*(3-2*xf), zf*zf*(3-2*zf)
	return lerp(lerp(hash(xi,zi,seed),hash(xi+1,zi,seed),sx),lerp(hash(xi,zi+1,seed),hash(xi+1,zi+1,seed),sx),sz)
}
func (w *World) heightAt(x,z,seed int) int {
	h := (smoothNoise(float64(x)/24,float64(z)/24,seed)+smoothNoise(float64(x)/9,float64(z)/9,seed+7)*.4)/1.4
	return int(math.Floor(float64(w.seaLevel-2)+h*float64(w.SY)*.34))
}
func (w *World) generate(seed int) {
	for x:=0;x<w.SX;x++ { for z:=0;z<w.SZ;z++ {
		height:=int(clamp(float64(w.heightAt(x,z,seed)),1,float64(w.SY-6)))
		for y:=0;y<=height;y++ { id:=STONE; if y==height { if height<=w.seaLevel {id=SAND} else {id=GRASS} } else if y>=height-3 { if height<=w.seaLevel+1 {id=SAND} else {id=DIRT} }; w.set(x,y,z,id) }
		for y:=height+1;y<=w.seaLevel;y++ { w.set(x,y,z,WATER) }
		if height>w.seaLevel+1 && x>2 && z>2 && x<w.SX-3 && z<w.SZ-3 && hash(x,z,seed+99)>.985 { w.growTree(x,height+1,z) }
	} }
}
func (w *World) growTree(x,y,z int) {
	for i:=0;i<4;i++ { w.set(x,y+i,z,WOOD) }; topY:=y+4
	for dy:=-2;dy<=1;dy++ { r:=1; if dy<=0 {r=2}; for dx:=-r;dx<=r;dx++ { for dz:=-r;dz<=r;dz++ { if dx*dx+dz*dz<=r*r+1 && w.get(x+dx,topY+dy,z+dz)==AIR { w.set(x+dx,topY+dy,z+dz,LEAVES) } } } }
}
func (w *World) spawnPoint() Vec3 {
	cx,cz:=w.SX/2,w.SZ/2; for y:=w.SY-1;y>=1;y-- { if isSolid(w.get(cx,y,cz)) && w.get(cx,y,cz)!=WATER { return vec(float64(cx)+.5,float64(y)+2.6,float64(cz)+.5) } }; return vec(float64(cx)+.5,float64(w.SY-4),float64(cz)+.5)
}
func voxelTint(x,y,z int) float64 { h:=uint32(x*73856093 ^ y*19349663 ^ z*83492791); h^=h>>15; return .9+float64(h%1000)/1000*.2 }

const playerWidth=.6
const playerHeight=1.8
const eyeHeight=1.62
type Movement struct { f,s float64; sprint,jump,up,down bool }
type Player struct { pos,vel Vec3; yaw,pitch float64; grounded,flying bool }
func newPlayer(spawn Vec3) *Player { return &Player{pos:vec(spawn.x,spawn.y-eyeHeight,spawn.z),yaw:.6,pitch:-.35} }
func (p *Player) eye() Vec3 { return vec(p.pos.x,p.pos.y+eyeHeight,p.pos.z) }
func (p *Player) look(dy,dp float64) { p.yaw+=dy; p.pitch=clamp(p.pitch+dp,-1.5,1.5) }
func (p *Player) update(w *World,dt float64,m Movement) {
	dt=math.Min(dt,.05); fwd,right:=forwardFromAngles(p.yaw,0),rightFromYaw(p.yaw); speed:=5.2; if m.sprint {speed=8.5}
	wx,wz:=fwd.x*m.f+right.x*m.s,fwd.z*m.f+right.z*m.s; wl:=math.Hypot(wx,wz); if wl==0 {wl=1}; moving:=0.0; if math.Abs(m.f)+math.Abs(m.s)>0 {moving=1}; wx=wx/wl*speed*moving; wz=wz/wl*speed*moving
	if p.flying { p.vel.x,p.vel.z=wx,wz; p.vel.y=0; if m.up {p.vel.y+=speed}; if m.down {p.vel.y-=speed} } else { control:=.6; if p.grounded {control=1}; p.vel.x+=(wx-p.vel.x)*control; p.vel.z+=(wz-p.vel.z)*control; p.vel.y-=26*dt; if m.jump&&p.grounded {p.vel.y=8.4;p.grounded=false} }
	p.grounded=false; p.moveAxis(w,'x',p.vel.x*dt); p.moveAxis(w,'z',p.vel.z*dt); p.moveAxis(w,'y',p.vel.y*dt)
}
func (p *Player) collides(w *World,pos Vec3) bool {
	h:=playerWidth/2; e:=.0001; minX,maxX:=int(math.Floor(pos.x-h+e)),int(math.Floor(pos.x+h-e)); minY,maxY:=int(math.Floor(pos.y+e)),int(math.Floor(pos.y+playerHeight-e)); minZ,maxZ:=int(math.Floor(pos.z-h+e)),int(math.Floor(pos.z+h-e))
	for x:=minX;x<=maxX;x++ { for y:=minY;y<=maxY;y++ { for z:=minZ;z<=maxZ;z++ { if isSolid(w.get(x,y,z)) {return true} } } }; return false
}
func (p *Player) moveAxis(w *World,axis byte,delta float64) {
	if delta==0{return}; old:=p.pos; trial:=p.pos; switch axis {case 'x':trial.x+=delta;case 'y':trial.y+=delta;case 'z':trial.z+=delta}; if !p.collides(w,trial){p.pos=trial;return}; e,h:=.001,playerWidth/2
	switch axis { case 'y': if delta<0 {p.pos.y=math.Floor(p.pos.y+delta)+1+e;p.grounded=true} else {p.pos.y=math.Floor(p.pos.y+playerHeight+delta)-playerHeight-e};p.vel.y=0; case 'x':if delta>0 {p.pos.x=math.Floor(p.pos.x+h+delta)-h-e}else{p.pos.x=math.Floor(p.pos.x-h+delta)+1+h+e};p.vel.x=0; case 'z':if delta>0 {p.pos.z=math.Floor(p.pos.z+h+delta)-h-e}else{p.pos.z=math.Floor(p.pos.z-h+delta)+1+h+e};p.vel.z=0 }
	if p.collides(w,p.pos){p.pos=old}
}

const csi="\x1b["
type Framebuffer struct { cols,rows,w,h int; front,back []Color }
func newFramebuffer(cols,rows int)*Framebuffer{f:=&Framebuffer{};f.resize(cols,rows);return f}
func (f *Framebuffer) resize(cols,rows int){f.cols,f.rows,f.w,f.h=cols,rows,cols,rows*2;n:=f.w*f.h;f.front=make([]Color,n);f.back=make([]Color,n);for i:=range f.front{f.front[i]=Color{-1,-1,-1}}}
func (f *Framebuffer) set(x,y int,c Color){if x>=0&&y>=0&&x<f.w&&y<f.h{f.back[y*f.w+x]=c}}
func (f *Framebuffer) flush()string{var b strings.Builder;var lastFg,lastBg Color;hasFg,hasBg:=false,false;cr,cc:=-1,-1;for y:=0;y<f.rows;y++{for x:=0;x<f.cols;x++{it,ib:=y*2*f.w+x,(y*2+1)*f.w+x;tn,bn:=f.back[it],f.back[ib];if tn==f.front[it]&&bn==f.front[ib]{continue};if cr!=y||cc!=x{fmt.Fprintf(&b,"%s%d;%dH",csi,y+1,x+1)};if !hasFg||lastFg!=tn{fmt.Fprintf(&b,"%s38;2;%d;%d;%dm",csi,tn[0],tn[1],tn[2]);lastFg=tn;hasFg=true};if !hasBg||lastBg!=bn{fmt.Fprintf(&b,"%s48;2;%d;%d;%dm",csi,bn[0],bn[1],bn[2]);lastBg=bn;hasBg=true};b.WriteString("▀");f.front[it],f.front[ib]=tn,bn;cr,cc=y,x+1}};if b.Len()>0{b.WriteString(csi+"0m")};return b.String()}

type Hit struct { hit bool; block,x,y,z int; face Face; dist float64; px,py,pz int }
func raycast(w *World,o,d Vec3,maxDist float64) Hit {
	vx,vy,vz:=int(math.Floor(o.x)),int(math.Floor(o.y)),int(math.Floor(o.z));sx,sy,sz:=-1,-1,-1;if d.x>0{sx=1};if d.y>0{sy=1};if d.z>0{sz=1};inf:=math.Inf(1);idx,idy,idz:=inf,inf,inf;if d.x!=0{idx=1/d.x};if d.y!=0{idy=1/d.y};if d.z!=0{idz=1/d.z};tdx,tdy,tdz:=math.Abs(idx),math.Abs(idy),math.Abs(idz);nx,ny,nz:=o.x-float64(vx),o.y-float64(vy),o.z-float64(vz);if d.x>0{nx=float64(vx+1)-o.x};if d.y>0{ny=float64(vy+1)-o.y};if d.z>0{nz=float64(vz+1)-o.z};tmx,tmy,tmz:=inf,inf,inf;if d.x!=0{tmx=nx*tdx};if d.y!=0{tmy=ny*tdy};if d.z!=0{tmz=nz*tdz};face,t:=Top,0.0;px,py,pz:=vx,vy,vz
	for i:=0;i<int(math.Ceil(maxDist*2))+8;i++{block:=w.get(vx,vy,vz);if block!=AIR{return Hit{true,block,vx,vy,vz,face,t,px,py,pz}};px,py,pz=vx,vy,vz;if tmx<=tmy&&tmx<=tmz{vx+=sx;t=tmx;tmx+=tdx;if sx>0{face=West}else{face=East}}else if tmy<=tmz{vy+=sy;t=tmy;tmy+=tdy;if sy>0{face=Bottom}else{face=Top}}else{vz+=sz;t=tmz;tmz+=tdz;if sz>0{face=North}else{face=South}};if t>maxDist||vy<0||vy>=w.SY{break}}
	return Hit{dist:math.Inf(1)}
}

type Camera struct{pos Vec3;yaw,pitch,fov float64}
type Renderer struct{fb *Framebuffer;maxDist float64}
func newRenderer(c,r int)*Renderer{return &Renderer{newFramebuffer(c,r),60}}
func (r *Renderer) render(w *World,cam Camera,selected *Hit){W,H:=r.fb.w,r.fb.h;forward,right:=forwardFromAngles(cam.yaw,cam.pitch),rightFromYaw(cam.yaw);up:=normalize(cross(forward,right));halfH:=math.Tan(cam.fov/2);halfW:=halfH*float64(W)/float64(H);skyTop,skyH,fog,ground:=rgb(74,140,224),rgb(178,214,245),rgb(178,214,245),rgb(120,120,130);for py:=0;py<H;py++{sy:=1-2*(float64(py)+.5)/float64(H);for px:=0;px<W;px++{sx:=2*(float64(px)+.5)/float64(W)-1;d:=normalize(add(add(forward,scale(right,sx*halfW)),scale(up,sy*halfH)));hit:=raycast(w,cam.pos,d,r.maxDist);var color Color;if hit.hit{k:=faceShade(hit.face)*voxelTint(hit.x,hit.y,hit.z);color=shade(faceColor(hit.block,hit.face),k);ft:=math.Min(1,hit.dist/r.maxDist);color=mix(color,fog,ft*ft*.9);if selected!=nil&&hit.x==selected.x&&hit.y==selected.y&&hit.z==selected.z{color=mix(color,rgb(255,255,255),.35)}}else if d.y>=0{color=mix(skyH,skyTop,math.Min(1,d.y*1.6))}else{color=mix(skyH,ground,math.Min(1,-d.y*1.4))};r.fb.set(px,py,color)}}}

type Input struct{mu sync.Mutex;lastSeen map[string]time.Time;breakBlock,placeBlock,toggleFly,quit bool;hotbar int;hasHotbar bool;lookDX,lookDY,wheel int;lastX,lastY int;hasMouse bool}
var mouseRE=regexp.MustCompile(`\x1b\[<(\d+);(\d+);(\d+)([Mm])`)
func newInput()*Input{return &Input{lastSeen:make(map[string]time.Time)}}
func (in *Input) feed(chunk string){in.mu.Lock();defer in.mu.Unlock();now:=time.Now();matches:=mouseRE.FindAllStringSubmatch(chunk,-1);if len(matches)>0{for _,m:=range matches{b,_:=strconv.Atoi(m[1]);x,_:=strconv.Atoi(m[2]);y,_:=strconv.Atoi(m[3]);press:=m[4]=="M";motion,wheel:=(b&32)!=0,(b&64)!=0;button:=b&3;if motion&&in.hasMouse{in.lookDX+=x-in.lastX;in.lookDY+=y-in.lastY}else if wheel&&press{if button==0{in.wheel--}else{in.wheel++}}else if press{if button==0{in.breakBlock=true};if button==2{in.placeBlock=true}};in.lastX,in.lastY,in.hasMouse=x,y,true};return};switch chunk{case "\x1b[A":in.lookDY--;return;case "\x1b[B":in.lookDY++;return;case "\x1b[C":in.lookDX++;return;case "\x1b[D":in.lookDX--;return};for _,ch:=range chunk{c:=strings.ToLower(string(ch));if c=="\x03"||c=="q"{in.quit=true;continue};if ch==' '{in.lastSeen[" "]=now;continue};if c>="1"&&c<="9"{in.hotbar=int(c[0]-'1');in.hasHotbar=true;continue};if c=="f"{in.toggleFly=true;continue};if c=="e"{in.breakBlock=true;continue};if c=="r"{in.placeBlock=true;continue};if strings.Contains("wasd",c)||c=="\x1b"{in.lastSeen[c]=now};if strings.ContainsRune("WASD",ch){in.lastSeen[c]=now;in.lastSeen["sprint"]=now}}}
func (in *Input) snapshot()(Movement,bool,bool,bool,bool,int,bool,int,int,int){in.mu.Lock();defer in.mu.Unlock();held:=func(k string)bool{t,ok:=in.lastSeen[k];return ok&&time.Since(t)<130*time.Millisecond};m:=Movement{f:btoi(held("w"))-btoi(held("s")),s:btoi(held("d"))-btoi(held("a")),sprint:held("sprint"),jump:held(" "),up:held(" "),down:held("sprint")};return m,in.breakBlock,in.placeBlock,in.toggleFly,in.quit,in.hotbar,in.hasHotbar,in.lookDX,in.lookDY,in.wheel}
func (in *Input) endFrame(){in.mu.Lock();defer in.mu.Unlock();in.breakBlock,in.placeBlock,in.toggleFly,in.hasHotbar=false,false,false,false;in.lookDX,in.lookDY,in.wheel=0,0,0}
func btoi(v bool)float64{if v{return 1};return 0}

func at(r,c int)string{return fmt.Sprintf("%s%d;%dH",csi,r,c)}
func fg(r,g,b int)string{return fmt.Sprintf("%s38;2;%d;%d;%dm",csi,r,g,b)}
func bg(r,g,b int)string{return fmt.Sprintf("%s48;2;%d;%d;%dm",csi,r,g,b)}
const reset="\x1b[0m"
func helpOverlay(cols,rows int)string{lines:=[]string{"  TERMINAL MINECRAFT  ","","  WASD  move        Space  jump","  Arrows / mouse    look around","  Left-click / E    break block","  Right-click / R   place block","  1-9 / wheel       select block","  F                  toggle fly","  Q / Ctrl-C         quit","","  Press any key to start..."};var b strings.Builder;start:=max(1,(rows-len(lines))/2);for i,s:=range lines{col:=max(1,(cols-len(s))/2);style:=fg(230,230,230);if i==0{style=bg(40,40,90)+fg(255,255,255)+csi+"1m"};b.WriteString(at(start+i,col)+style+s+reset)};return b.String()}
func drawHUD(cols,rows,fps int,pos Vec3,hotbar []int,sel int,looking string,flying bool)string{var b strings.Builder;b.WriteString(fg(255,255,255)+csi+"1m"+at(rows/2,cols/2)+"+"+reset);fmt.Fprintf(&b,"%s%s%s FPS %3d  XYZ %.1f %.1f %.1f %s",at(1,1),bg(0,0,0),fg(230,230,230),fps,pos.x,pos.y,pos.z,reset);fly:="";if flying{fly="   [FLY]"};b.WriteString(at(2,1)+bg(0,0,0)+fg(200,220,255)+" Looking at: "+looking+fly+" "+reset);visible:=0;for _,id:=range hotbar{visible+=3+min(6,len(blocks[id].name))};start:=max(1,(cols-visible)/2);b.WriteString(at(rows,start));for i,id:=range hotbar{name:=blocks[id].name;if len(name)>6{name=name[:6]};if i==sel{b.WriteString(bg(255,255,255)+fg(0,0,0)+csi+"1m")}else{c:=blocks[id].side;b.WriteString(bg(c[0]/3,c[1]/3,c[2]/3)+fg(240,240,240))};fmt.Fprintf(&b," %d:%s %s",i+1,name,reset)};return b.String()}

func main(){fd:=int(os.Stdin.Fd());if !term.IsTerminal(fd)||!term.IsTerminal(int(os.Stdout.Fd())){fmt.Fprintln(os.Stderr,"Terminal Minecraft needs a real interactive terminal (a TTY).");os.Exit(1)};old,err:=term.MakeRaw(fd);if err!=nil{fmt.Fprintln(os.Stderr,err);os.Exit(1)};restored:=false;restore:=func(){if restored{return};restored=true;fmt.Print(csi+"?1000l"+csi+"?1003l"+csi+"?1006l"+csi+"?25h"+csi+"?1049l");_ = term.Restore(fd,old)};defer restore();fmt.Print(csi+"?1049h"+csi+"?25l"+csi+"?1000h"+csi+"?1003h"+csi+"?1006h"+csi+"2J");sig:=make(chan os.Signal,1);signal.Notify(sig,os.Interrupt,syscall.SIGTERM);go func(){<-sig;restore();os.Exit(0)}()
	w:=newWorld(96,48,96,20240722);p:=newPlayer(w.spawnPoint());cols,rows,err:=term.GetSize(int(os.Stdout.Fd()));if err!=nil{cols,rows=80,24};rc:=func()int{return max(20,min(cols,200))};rr:=func()int{return max(8,min(rows,60))};renderer:=newRenderer(rc(),rr());input:=newInput();var started atomic.Bool;go func(){buf:=make([]byte,256);for{n,e:=os.Stdin.Read(buf);if e!=nil{return};if !started.Load(){started.Store(true);continue};input.feed(string(buf[:n]))}}();fmt.Print(helpOverlay(rc(),rr()));hotbar:=[]int{1,2,3,4,5,6,8,9};selected:=0;last:=time.Now();fpsSmooth:=0.0;ticker:=time.NewTicker(33*time.Millisecond);defer ticker.Stop()
	for range ticker.C{if restored{return};if nc,nr,e:=term.GetSize(int(os.Stdout.Fd()));e==nil{if nc!=cols||nr!=rows{cols,rows=nc,nr;renderer.fb.resize(rc(),rr());fmt.Print(csi+"2J")}};if !started.Load(){continue};now:=time.Now();dt:=now.Sub(last).Seconds();last=now;m,br,pl,fly,quit,hs,hasHS,dx,dy,wheel:=input.snapshot();if quit{return};p.look(float64(dx)*.05,-float64(dy)*.05);if wheel!=0{selected=(selected+wheel+len(hotbar)*8)%len(hotbar)};if hasHS&&hs<len(hotbar){selected=hs};if fly{p.flying=!p.flying};p.update(w,dt,m);eye:=p.eye();hit:=raycast(w,eye,forwardFromAngles(p.yaw,p.pitch),6);looking:="-";var selectedHit *Hit;if hit.hit{looking=blocks[hit.block].name;selectedHit=&hit;if br{w.set(hit.x,hit.y,hit.z,AIR)};if pl{fx,fz:=int(math.Floor(p.pos.x)),int(math.Floor(p.pos.z));feet,head:=int(math.Floor(p.pos.y)),int(math.Floor(p.pos.y+playerHeight));inside:=hit.px==fx&&hit.pz==fz&&(hit.py==feet||hit.py==head);if !inside{w.set(hit.px,hit.py,hit.pz,hotbar[selected])}}};renderer.render(w,Camera{eye,p.yaw,p.pitch,1.2},selectedHit);fmt.Print(renderer.fb.flush());fps:=0.0;if dt>0{fps=1/dt};if fpsSmooth==0{fpsSmooth=fps}else{fpsSmooth=fpsSmooth*.9+fps*.1};fmt.Print(drawHUD(rc(),rr(),int(math.Round(fpsSmooth)),p.pos,hotbar,selected,looking,p.flying));input.endFrame()}
}
