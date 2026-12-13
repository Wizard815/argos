// Bundled into builder/src/ui/vendor/meshview.js (see builder/src/ui/vendor/README.md).
import * as THREE from "three";
import { GLTFLoader } from "three/examples/jsm/loaders/GLTFLoader.js";
import { OrbitControls } from "three/examples/jsm/controls/OrbitControls.js";

// showMesh(container, url) -> dispose(). Drag to turn, wheel to zoom.
export function showMesh(box, url, onError) {
  const w = box.clientWidth || 600, hgt = box.clientHeight || 450;
  const renderer = new THREE.WebGLRenderer({ antialias: true, alpha: true });
  renderer.setPixelRatio(Math.min(2, window.devicePixelRatio || 1));
  renderer.setSize(w, hgt);
  renderer.outputColorSpace = THREE.SRGBColorSpace;
  box.append(renderer.domElement);
  const scene = new THREE.Scene();
  scene.add(new THREE.HemisphereLight(0xffffff, 0x444444, 2.2));
  const sun = new THREE.DirectionalLight(0xffffff, 2);
  sun.position.set(3, 5, 4);
  scene.add(sun);
  const camera = new THREE.PerspectiveCamera(40, w / hgt, 0.01, 100);
  const controls = new OrbitControls(camera, renderer.domElement);
  controls.enableDamping = true;
  controls.autoRotate = true;
  controls.autoRotateSpeed = 1.5;
  controls.addEventListener("start", () => (controls.autoRotate = false));
  let frame = 0, gone = false;
  new GLTFLoader().load(url, (gltf) => {
    if (gone) return;
    const obj = gltf.scene;
    const bounds = new THREE.Box3().setFromObject(obj);
    const size = bounds.getSize(new THREE.Vector3()).length() || 1;
    obj.position.sub(bounds.getCenter(new THREE.Vector3()));
    scene.add(obj);
    camera.position.set(0, size * 0.25, size * 1.3);
    controls.target.set(0, 0, 0);
    controls.update();
  }, undefined, (e) => onError && onError(e));
  const tick = () => { frame = requestAnimationFrame(tick); controls.update(); renderer.render(scene, camera); };
  tick();
  const ro = new ResizeObserver(() => {
    const W = box.clientWidth, H = box.clientHeight;
    if (!W || !H) return;
    renderer.setSize(W, H); camera.aspect = W / H; camera.updateProjectionMatrix();
  });
  ro.observe(box);
  return () => {
    gone = true; cancelAnimationFrame(frame); ro.disconnect(); controls.dispose();
    scene.traverse((o) => { o.geometry?.dispose(); [].concat(o.material || []).forEach((m) => { Object.values(m).forEach((v) => v?.isTexture && v.dispose()); m.dispose(); }); });
    renderer.dispose(); renderer.domElement.remove();
  };
}
