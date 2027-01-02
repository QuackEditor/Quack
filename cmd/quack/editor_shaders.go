package main

const shaderVersion = "#version 330 core\n"

const vertexShader = `layout(location=0) in vec4 rect;
layout(location=1) in vec2 origin;
layout(location=2) in uint tint;
uniform vec4 screen; // size in pixels and origin in clip coordinates
uniform float caretFade;
#ifdef WEB
uniform vec4 webThumb[4];
flat out vec2 thumbShape;
#endif
out vec2 uv;
flat out vec4 ink;
flat out int kind;
void main(){
 vec2 size=rect.zw;
 bool map=origin.x==-2.;
 // When scrolling past the end, rect.w spans the line starts. Include
 // the last stroke even if a whole line is less than half a pixel high.
 if(map && origin.y<0.) size.y+=float(tint>>24u);
 vec2 d=vec2(gl_VertexID & 1,gl_VertexID >> 1)*size;
 gl_Position=vec4((rect.xy+d)/screen.xy*vec2(2,-2)+screen.zw,0,1);
 uv=(origin+d)/1024.;
 kind=origin.x<0. ? 1 : (origin.x>=1024. ? 2 : 0);
 ink=vec4((tint>>16u)&255u,(tint>>8u)&255u,tint&255u,255u-(tint>>24u))/255.;
 if(origin.x==-3.) ink.a*=1.-caretFade;
#ifdef WEB
 thumbShape=vec2(0.);
 if(origin.x<=-6. && origin.x>=-9.){
  int i=int(-origin.x)-6;
  vec4 bar=webThumb[i];
  vec2 sz=vec2(origin.y,bar.z);
  vec2 offset=vec2(gl_VertexID & 1,gl_VertexID >> 1)*sz;
  vec2 pos=bar.xy+offset;
  if((i & 1)!=0) pos=pos.yx;
  gl_Position=vec4((rect.xy+pos)/screen.xy*vec2(2,-2)+screen.zw,0,1);
  uv=offset-0.5*sz;
  thumbShape=vec2(0.5*sz.x,0.5*(sz.y-sz.x));
  ink.a*=bar.w;
  kind=8;
  return;
 }
 if(origin.x==-4. || origin.x==-5.){
  kind=int(-origin.x);
  uv=d;
  // Only oversized panes request a lower-resolution surface.
  if(tint!=0u){kind+=2;uv=d/size*vec2(tint>>16u,tint&65535u);}
 }
#endif
 if(map){
  kind=3;
  float rows=abs(origin.y);
  float stepY=rect.w/(origin.y<0. ? rows-1. : rows);
  // Leave one eighth of each row clear, with a cap for short files.
  float stroke=min(float(tint>>24u),stepY*(3./4.));
  float left=float((tint>>8u)&65535u);
  uv=vec2(left+d.x/size.x*float(tint&255u),d.y);
  ink=vec4(stroke,stepY,1./stepY,rows);
 }
}`
const fragmentShader = `in vec2 uv;
flat in vec4 ink;
flat in int kind;
uniform sampler2D atlas;
uniform sampler2D overview;
#ifdef WEB
flat in vec2 thumbShape;
uniform sampler2D webTab, webSide;
#endif
out vec4 color;
vec4 mapStroke(int row,float y){
 float top=float(row)*ink.y-y;
 float coverage=max(0.,min(1.,top+ink.x)-max(0.,top));
 vec4 c=texelFetch(overview,ivec2(int(uv.x),row),0);
 c.a*=coverage;
 return c;
}
vec4 mapPixel(){
 // Find the strokes whose ends and starts overlap the pixel [y, y+1).
 float y=floor(uv.y);
 int first=max(0,int(floor((y-ink.x)*ink.z))+1);
 int last=int(min(ink.w,ceil((y+1.)*ink.z)))-1;
 vec4 c=mapStroke(last,y);
 if(first>=last) return c;
 // Blend shared pixels in premultiplied color so gaps stay transparent.
 vec4 sum=vec4(c.rgb*c.a,c.a);
 for(int row=first;row<last;row++){
  c=mapStroke(row,y);
  sum+=vec4(c.rgb*c.a,c.a);
 }
 if(sum.a>0.) sum.rgb/=sum.a;
 return sum;
}
void main(){
 if(kind==3){
  color=mapPixel();
  // Lift faint strokes after filtering, keeping gaps clear and full ink
  // at the original 204/255 opacity from paintLine.
  color.a+=0.5*color.a*(0.8-color.a);
#ifdef WEB
 }else if(kind==4){
  // Clip shrinking panes and extend only the exposed edge while growing.
  color=texelFetch(webTab,min(ivec2(uv),textureSize(webTab,0)-1),0);
 }else if(kind==5){
  color=texelFetch(webSide,min(ivec2(uv),textureSize(webSide,0)-1),0);
 }else if(kind==6){
  color=texture(webTab,uv/vec2(textureSize(webTab,0)));
 }else if(kind==8){
  color=ink;
  float dist=length(vec2(uv.x,max(abs(uv.y)-thumbShape.y,0.)));
  color.a*=clamp(thumbShape.x+0.5-dist,0.,1.);
 }else if(kind==7){
  color=texture(webSide,uv/vec2(textureSize(webSide,0)));
#endif
 }else if(kind==2){
  ivec2 p=ivec2(uv*1024.);
  p.x=(p.x-1024)*4;
  color=vec4(texelFetch(atlas,p,0).r,texelFetch(atlas,p+ivec2(1,0),0).r,
             texelFetch(atlas,p+ivec2(2,0),0).r,texelFetch(atlas,p+ivec2(3,0),0).r);
  color.a*=ink.a;
 }else{
  color=vec4(ink.rgb,ink.a*(kind==1 ? 1. : texture(atlas,uv).r));
 }
}`
