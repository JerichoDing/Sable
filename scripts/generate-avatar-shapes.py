#!/usr/bin/env python3
"""Vectorize the user's Grok Bot picker reference. Requires Pillow/numpy/scipy.
Usage: python3 scripts/generate-avatar-shapes.py /path/to/grok-bot.png
Only the 13 character silhouettes and capsule-eye measurements are retained.
"""
import sys, hashlib
import numpy as np
from PIL import Image
from scipy import ndimage as nd

img=Image.open(sys.argv[1]).convert('RGB')
shapes=[('round','圆团',123,271),('cloud','云朵',179,271),('square','方块',235,271),('star','四角星',291,271),('twin','双瓣',347,271),('heart','爱心',123,327),('flower','花朵',179,327),('egg','蛋形',235,327),('bean','豆子',291,327),('triangle','圆角三角',347,327),('arch','拱形',179,383),('plus','十字',235,383),('hex','六边形',291,383)]

def outline(mask):
    # Directed boundary edges around covered pixels, including concave corners.
    edges={}
    for y,x in zip(*np.where(mask)):
        if y==0 or not mask[y-1,x]:edges[(x,y)]=(x+1,y)
        if x==mask.shape[1]-1 or not mask[y,x+1]:edges[(x+1,y)]=(x+1,y+1)
        if y==mask.shape[0]-1 or not mask[y+1,x]:edges[(x+1,y+1)]=(x,y+1)
        if x==0 or not mask[y,x-1]:edges[(x,y+1)]=(x,y)
    loops=[]
    while edges:
        start=next(iter(edges));p=start;loop=[]
        while p in edges:
            loop.append(p);p=edges.pop(p)
            if p==start:break
        loops.append(loop)
    points=np.array(max(loops,key=len),dtype=float)
    points=nd.gaussian_filter1d(points,2,axis=0,mode='wrap')
    points=np.vstack([points,points[:1]])
    distances=np.r_[0,np.cumsum(np.linalg.norm(np.diff(points,axis=0),axis=1))]
    at=np.linspace(0,distances[-1],128,endpoint=False)
    return np.column_stack([np.interp(at,distances,points[:,i]) for i in range(2)])

out='''// Generated from the user-provided grok-bot.png picker reference.
// Artwork only; no reconstructed application code or runtime is included.
// Regenerate with scripts/generate-avatar-shapes.py (Pillow, NumPy, SciPy).
// Source SHA-256: %s
package whale

var referenceCharacters = map[string]*character{
''' % hashlib.sha256(open(sys.argv[1],'rb').read()).hexdigest()
for name,label,x,y in shapes:
    crop=(174,64,296,186) if name=='star' else (x-22,y-22,x+22,y+22)
    rgb=np.asarray(img.crop(crop),dtype=float)
    coverage=np.clip((rgb[:,:,1]-rgb[:,:,0])/np.max(rgb[:,:,1]-rgb[:,:,0]),0,1)
    coverage=nd.zoom(coverage,8,order=1)
    ink=coverage>.5
    body=nd.binary_fill_holes(nd.binary_closing(ink,iterations=6) if name=="triangle" else ink) | ink
    points=outline(body)
    low,high=points.min(axis=0),points.max(axis=0)
    scale=92/max(high-low);center=(high+low)/2
    points=(points-center)*scale+50
    holes,count=nd.label(body & ~ink)
    ids=sorted(range(1,count+1),key=lambda n:np.sum(holes==n),reverse=True)[:2]
    eyes=[]
    for n in ids:
        yy,xx=np.where(holes==n)
        coords=np.column_stack([xx+.5,yy+.5]);mean=coords.mean(axis=0)
        vals,vecs=np.linalg.eigh(np.cov((coords-mean).T));long=vecs[:,1]
        if long[1]<0:long=-long
        short=np.array([long[1],-long[0]])
        width=(np.ptp((coords-mean)@short)+1)*scale
        height=(np.ptp((coords-mean)@long)+1)*scale
        pos=(mean-center)*scale+50
        angle=np.degrees(np.arctan2(long[1],long[0]))-90
        eyes.append([*pos,width,height,angle])
    eyes.sort()
    if len(eyes)!=2:raise RuntimeError(name+' does not have two eyes')
    out+='"'+name+'": newCharacter([][2]float32{\n'
    for i in range(0,len(points),8):out+=''.join('{%.4f,%.4f},'%tuple(p) for p in points[i:i+8])+'\n'
    out+='}, [][5]float64{'+''.join('{'+','.join('%.4f'%n for n in e)+'},' for e in eyes)+'}),\n'
out+='}\n'
open('internal/whale/reference_shapes.go','w').write(out)
