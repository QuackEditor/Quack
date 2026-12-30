package main

/*
#define SDL_MAIN_HANDLED
#define GL_GLEXT_PROTOTYPES 1
#include <SDL3/SDL.h>
#include <stdlib.h>
#ifdef __APPLE__
#define GL_SILENCE_DEPRECATION
#include <OpenGL/gl3.h>
#elif defined(_WIN32)
#include <GL/gl.h>
#include <SDL3/SDL_opengl_glext.h>
#else
#include <SDL3/SDL_opengl.h>
#endif

static void attackDraw(GLuint buffer, GLuint program, const void *data, int count) {
 glUseProgram(program);
 glBindBuffer(GL_ARRAY_BUFFER,buffer);
 glBufferData(GL_ARRAY_BUFFER,count*24,data,GL_STREAM_DRAW);
 glVertexAttribPointer(0,4,GL_FLOAT,GL_FALSE,24,0);
 glVertexAttribPointer(1,1,GL_FLOAT,GL_FALSE,24,(void*)16);
 glVertexAttribIPointer(2,1,GL_UNSIGNED_INT,24,(void*)20);
 for(int i=0;i<3;i++) glVertexAttribDivisor(i,0);
 glDrawArrays(GL_TRIANGLES,0,count);
}
*/
import "C"

import (
	"errors"
	"unsafe"
)

const attackVS = shaderVersion + `layout(location=0) in vec4 vertex;
layout(location=1) in float mode;
layout(location=2) in uint tint;
uniform vec2 size;
out vec2 uv;
out vec4 ink;
flat out int kind;
void main(){
 gl_Position=vec4(vertex.xy/size*vec2(2,-2)+vec2(-1,1),0,1);
 uv=vertex.zw;
 kind=int(mode);
 ink=vec4((tint>>16u)&255u,(tint>>8u)&255u,tint&255u,255u-(tint>>24u))/255.;
}`

const attackFS = shaderVersion + `in vec2 uv;
in vec4 ink;
flat in int kind;
uniform sampler2D frame, damage, duck;
uniform vec2 size;
uniform float cell;
out vec4 color;

float hash(vec2 p){
 vec3 q=fract(p.xyx*vec3(.1031,.1030,.0973));
 q+=dot(q,q.yzx+33.33);
 return fract((q.x+q.y)*q.z);
}
vec3 sky(vec2 p) {
 float fog=max(0.,1.-abs(p.y+p.x*.37-530.)*.0025);
 vec3 c=mix(vec3(.016,.022,.052),vec3(.11,.097,.225),fog*fog);
 vec2 grid=p/17.;
 float star=hash(floor(grid));
 vec2 offset=vec2(fract(star*82.1),fract(star*45.4));
 float light=max(0.,1.-length(fract(grid)-offset)*13.);
 return c+vec3(.6,.8,1.)*light*step(.79,star)*star;
}
void main(){
 vec2 d=uv*2.-1.;
 color=ink;
 if(kind==1){
  vec2 p=uv*size;
  float hole=texture(damage,p/(cell*vec2(textureSize(damage,0)))).r;
  vec3 c;
  if(hole>.94){
   c=sky(p);
  }else{
   c=texture(frame,vec2(uv.x,1.-uv.y)).rgb;
   c*=1.-.26*dot(d,d);
   if(hole>0.){
    float n=hash(floor(p));
    c=mix(c,vec3(.048,.029,.046)*(.6+n),smoothstep(.0,.54,hole));
    c+=smoothstep(.58,.8,hole)*vec3(.54,.235,.08)*(.3+n);
    c+=smoothstep(.82,.94,hole)*vec3(.85,.66,.42)*n;
   }
  }
  color=vec4(c,1);
 }else if(kind==2){
  color.rgb*=texture(frame,vec2(uv.x,1.-uv.y)).rgb;
 }else if(kind==3){
  float a=max(0.,1.-length(d));
  color.a*=a*a;
 }else if(kind==4){
  color.a*=max(0.,1.-dot(d,d));
 }else if(kind==5){
  color*=texture(duck,uv);
 }else if(kind==6){
  float a=max(0.,1.-length(d)+.085*sin(d.x*11.)*sin(d.y*9.));
  color.a*=a*a*(3.-2.*a);
 }else if(kind==7){
  float k=1.-abs(d.y+.35);
  color.rgb=mix(vec3(.32,.13,.04),vec3(1.,.69,.2),max(0.,k));
  color.rgb+=vec3(.8,.8,.55)*smoothstep(.78,.97,k);
  if(abs(uv.x-.84)<.04 || uv.x<.08) color.rgb*=.38;
 }else if(kind==8){
  float bevel=smoothstep(.87,1.,max(abs(d.x),abs(d.y)));
  float band=1.-abs(d.x+.3*d.y);
  color.rgb*=1.14-.35*uv.y-.1*bevel;
  color.rgb+=vec3(.09,.1,.13)*pow(max(0.,band),4.);
 }
}`

type attackView struct {
	program, buffer C.GLuint
	textures        [3]C.GLuint
	arrow           C.SDL_Rect
}

func (w *window) mouseDown() bool {
	return C.SDL_GetMouseState(nil, nil) != 0
}

// Texture units 0–3 belong to the editor. Take a single GPU-local copy
// after the final batch so even split frames and WebViews are included.
func (w *window) captureAttack(g *attack) (*attackView, error) {
	C.glGetError() // Only report errors from capturing this frame.
	p, err := linkProgram(attackVS, attackFS)
	if err != nil {
		return nil, err
	}
	v := &attackView{program: p}
	C.glGenBuffers(1, &v.buffer)
	C.glGenTextures(3, &v.textures[0])
	C.glUseProgram(p)
	location := func(name string) C.GLint {
		s := C.CString(name)
		defer C.free(unsafe.Pointer(s))
		return C.glGetUniformLocation(p, s)
	}
	C.glUniform2f(location("size"), C.float(g.w), C.float(g.h))
	C.glUniform1f(location("cell"), C.float(g.damage.cell))
	for i, name := range []string{"frame", "damage", "duck"} {
		C.glUniform1i(location(name), C.int(4+i))
		C.glActiveTexture(C.GL_TEXTURE4 + C.GLenum(i))
		C.glBindTexture(C.GL_TEXTURE_2D, v.textures[i])
		C.glTexParameteri(C.GL_TEXTURE_2D, C.GL_TEXTURE_MIN_FILTER, C.GL_LINEAR)
		C.glTexParameteri(C.GL_TEXTURE_2D, C.GL_TEXTURE_MAG_FILTER, C.GL_LINEAR)
		C.glTexParameteri(C.GL_TEXTURE_2D, C.GL_TEXTURE_WRAP_S, C.GL_CLAMP_TO_EDGE)
		C.glTexParameteri(C.GL_TEXTURE_2D, C.GL_TEXTURE_WRAP_T, C.GL_CLAMP_TO_EDGE)
		switch i {
		case 0:
			C.glCopyTexImage2D(C.GL_TEXTURE_2D, 0, C.GL_RGBA8, 0, 0, C.int(w.pixelW), C.int(w.pixelH), 0)
		case 1:
			C.glTexImage2D(C.GL_TEXTURE_2D, 0, C.GL_R8, C.int(g.damage.cols*tileSize), C.int(g.damage.rows*tileSize), 0, C.GL_RED, C.GL_UNSIGNED_BYTE, nil)
		case 2:
			// Reuse the window artwork already decoded during startup.
			icon := appIcon(128)
			C.glTexImage2D(C.GL_TEXTURE_2D, 0, C.GL_RGBA8, 128, 128, 0, C.GL_RGBA, C.GL_UNSIGNED_BYTE, unsafe.Pointer(&icon.Pix[0]))
		}
	}
	C.glActiveTexture(C.GL_TEXTURE0)
	C.glUseProgram(w.program)
	if w.frame != nil {
		// Treat even the native drag and resize regions as ordinary targets.
		v.arrow = w.frame.arrow
		w.frame.arrow = C.SDL_Rect{}
		C.SDL_GetWindowSize(w.handle, &w.frame.arrow.w, &w.frame.arrow.h)
	}
	var x, y C.float
	C.SDL_GetMouseState(&x, &y)
	factor := float64(w.pixelScale/w.layoutScale) / g.scale
	if x >= 0 && y >= 0 && float64(x)*factor < g.w && float64(y)*factor < g.h {
		g.aim = vec2{float64(x) * factor, float64(y) * factor}
	}
	C.SDL_HideCursor()
	if C.glGetError() != C.GL_NO_ERROR {
		v.close(w)
		return nil, errors.New("Could not capture the editor frame")
	}
	return v, nil
}

func (v *attackView) present(w *window, g *attack) {
	m := &g.damage
	if m.dirty {
		C.glActiveTexture(C.GL_TEXTURE5)
		C.glTexSubImage2D(C.GL_TEXTURE_2D, 0, 0, 0, C.int(m.cols*tileSize), C.int(m.rows*tileSize), C.GL_RED, C.GL_UNSIGNED_BYTE, unsafe.Pointer(&m.mask[0]))
		C.glActiveTexture(C.GL_TEXTURE0)
		m.dirty = false
	}
	C.attackDraw(v.buffer, v.program, unsafe.Pointer(&g.vertices[0]), C.int(len(g.vertices)))
	w.restoreEditorBatch()
	w.present()
}

func (v *attackView) close(w *window) {
	C.SDL_ShowCursor()
	if w.frame != nil {
		w.frame.arrow = v.arrow
	}
	C.glDeleteBuffers(1, &v.buffer)
	C.glDeleteTextures(3, &v.textures[0])
	C.glDeleteProgram(v.program)
	w.compiler = compilerIdle{}
}
