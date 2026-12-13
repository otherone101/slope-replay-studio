"""Read the local Slope Plus 1.3.1 bundle for the native viewer, in memory."""
import struct
import sys

import texture2ddecoder
import UnityPy
from PIL import Image
from UnityPy.helpers.MeshHelper import MeshHandler


def component(obj, name):
    return next(c.read() for c in obj.m_Components if c.deref().type.name == name)


def mip_chain(texture, channel):
    """Return the six stored DXT1 levels of a 32x32 texture, top row first.

    Unity generated some of these levels with its own filter, so they are
    decoded as stored rather than rebuilt from level 0.
    """
    if (texture.m_Width, texture.m_Height, texture.m_MipCount, texture.m_TextureFormat) != (32, 32, 6, 10):
        raise ValueError("Unexpected texture layout for " + texture.m_Name)
    data = texture.image_data
    chain = bytearray()
    offset, side = 0, 32
    for _ in range(6):
        block = max(4, side)
        size = (block // 4) ** 2 * 8
        raw = texture2ddecoder.decode_bc1(data[offset:offset + size], block, block)
        offset += size
        level = Image.frombytes("RGBA", (block, block), raw, "raw", "BGRA").crop((0, 0, side, side))
        chain += level.transpose(Image.Transpose.FLIP_TOP_BOTTOM).getchannel(channel).tobytes()
        side //= 2
    if offset != len(data):
        raise ValueError("Unexpected mip data for " + texture.m_Name)
    return bytes(chain)


def main(bundle):
    env = UnityPy.load(bundle)
    files = {o.assets_file.name: o.assets_file for o in env.objects}
    shared = files["sharedassets0.assets"].objects
    registry = files["level0"].objects[610].read()
    raw = registry.m_Components[1].deref().get_raw_data()
    if registry.m_Name != "PrefabList" or len(raw) != 528:
        raise ValueError("Expected the Slope Plus 1.3.1 replay prefab table")
    prefabs = [shared[i].read() for _, i in struct.iter_unpack("<iq", raw[36:])]
    out = sys.stdout.buffer

    def draw_data(kind, mesh, material):
        handler = MeshHandler(mesh)
        handler.process()
        triangles = handler.get_triangles()[0]
        texture = next(v for key, v in material.m_SavedProperties.m_TexEnvs
                       if key == "_MainTex")
        red = material.m_Name.startswith("Peril")
        out.write(struct.pack("<4I", kind, len(handler.m_Vertices), len(triangles), red))
        out.write(mip_chain(texture.m_Texture.read(), "R" if red else "G"))
        for (x, y, z), (u, v) in zip(handler.m_Vertices, handler.m_UV0, strict=True):
            # Track objects are authored Z-up. The city uses a 45-degree
            # basis and the ball follows the recorded quaternion.
            if kind == 0:
                y, z = (y + z) * 2 ** -0.5, (z - y) * 2 ** -0.5
            elif kind != 41:
                y, z = z, -y
            u = u * texture.m_Scale.x + texture.m_Offset.x
            v = 1 - (v * texture.m_Scale.y + texture.m_Offset.y)
            out.write(struct.pack("<5f", x, y, z, u, v))
        for triangle in triangles:
            out.write(struct.pack("<3I", *triangle))

    for kind in (0, 1, 2, 3, 5, 6, 9, 10, 11, 12, 13, 14, 15, 19, 20,
                 22, 23, 29, 32, 33, 34, 35, 36, 38):
        prefab = prefabs[kind]
        mesh = component(prefab, "MeshFilter").m_Mesh.read()
        mat = component(prefab, "MeshRenderer").m_Materials[0].read()
        draw_data(kind, mesh, mat)
    draw_data(41, files["unity_default_resources"].objects[10207].read(), shared[20].read())
    # The HUD font: 6809 Chargen, as the game's score and replay display use.
    font = shared[131].read()
    if font.m_Name != "6809CHAR" or not font.m_FontData:
        raise ValueError("Expected the 6809 Chargen HUD font")
    data = bytes(font.m_FontData)
    out.write(struct.pack("<4I", 0xFFFFFFFF, len(data), 0, 0))
    out.write(data)


if __name__ == "__main__":
    main(sys.argv[1])
