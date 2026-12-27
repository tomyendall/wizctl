import asyncio
import json
import logging
import os
from pathlib import Path
from typing import Optional

from pywizlight import wizlight, PilotBuilder
from pywizlight.discovery import discover_lights
from pywizlight.exceptions import WizLightError

# pywizlight raises its own exception hierarchy (WizLightError and
# subclasses) for UDP send/recv failures rather than stdlib OSError, so every
# bulb call must catch this alongside asyncio.TimeoutError/OSError.
BULB_ERRORS = (asyncio.TimeoutError, OSError, ConnectionError, WizLightError)

try:
    from pywizlight.scenes import SCENES
except ImportError:
    SCENES = {}

from .models import BulbInfo, BulbState, SceneInfo

logger = logging.getLogger("wiz_manager")

DISCOVERY_TIMEOUT = 5.0
COMMAND_TIMEOUT = 3.0
STATE_TIMEOUT = 3.0

DEFAULT_BROADCAST = os.environ.get("WIZ_BROADCAST_ADDR", "255.255.255.255")
BULB_FILE = Path(os.environ.get("WIZ_BULB_FILE", Path(__file__).resolve().parent.parent / "bulb.json"))

# Built-in WiZ "scenes" that are actually static white looks rather than
# moving/color effects — surfaced as White presets in the UI instead of the
# scene grid, and never take a speed parameter.
WHITE_SCENE_IDS = {11, 12, 13, 14, 30, 34, 40}

# Rhythm (synced-to-music placeholder, id 1000) and the ten unconfigured
# "Custom Mode" slots (256-265) aren't real selectable scenes — pywizlight
# just reports them if the bulb happens to be in that state.
EXCLUDED_SCENE_IDS = {1000, *range(256, 266)}


def brightness_to_255(pct: int) -> int:
    return round(max(0, min(100, pct)) * 255 / 100)


def brightness_to_pct(value: Optional[int]) -> int:
    if value is None:
        return 0
    return round(max(0, min(255, value)) * 100 / 255)


class WizManager:
    """Owns discovery cache and per-bulb wizlight client instances."""

    def __init__(self, broadcast_space: str = DEFAULT_BROADCAST):
        self.broadcast_space = broadcast_space
        self._bulbs_by_ip: dict[str, wizlight] = {}
        self._info_cache: list[BulbInfo] = []
        self._manual_bulbs: dict[str, BulbInfo] = {}
        self._lock = asyncio.Lock()

    async def discover(self, force: bool = False) -> list[BulbInfo]:
        async with self._lock:
            if self._info_cache and not force:
                return self._info_cache

            try:
                found = await asyncio.wait_for(
                    discover_lights(broadcast_space=self.broadcast_space),
                    timeout=DISCOVERY_TIMEOUT,
                )
            except BULB_ERRORS as exc:
                logger.warning("Discovery failed: %s", exc)
                found = []

            infos: list[BulbInfo] = []
            for bulb in found:
                ip = bulb.ip
                self._bulbs_by_ip[ip] = bulb
                mac = None
                name = ip
                try:
                    bulb_type = await asyncio.wait_for(bulb.get_bulbtype(), timeout=STATE_TIMEOUT)
                    if bulb_type is not None:
                        name = getattr(bulb_type, "name", None) or ip
                except Exception:
                    pass
                try:
                    mac = await asyncio.wait_for(bulb.getMac(), timeout=STATE_TIMEOUT)
                except Exception:
                    mac = None
                infos.append(BulbInfo(ip=ip, mac=mac, name=name))

            # Preserve manually registered bulbs that broadcast discovery misses.
            discovered = {info.ip: info for info in infos}
            for ip, info in self._manual_bulbs.items():
                discovered.setdefault(ip, info)
            self._info_cache = list(discovered.values())
            return self._info_cache

    async def load_saved_bulbs(self) -> bool:
        """Load saved manual bulbs; return True if at least one responds."""
        if not BULB_FILE.exists():
            return False
        try:
            raw = json.loads(BULB_FILE.read_text(encoding="utf-8"))
            if not isinstance(raw, list):
                raise ValueError("expected a JSON list")
        except (OSError, json.JSONDecodeError, ValueError) as exc:
            logger.warning("Could not load saved bulbs from %s: %s", BULB_FILE, exc)
            return False

        saved: dict[str, BulbInfo] = {}
        for entry in raw:
            try:
                info = BulbInfo.model_validate(entry)
                saved[info.ip] = info
            except Exception as exc:
                logger.warning("Skipping invalid saved bulb entry %r: %s", entry, exc)
        if not saved:
            return False

        async with self._lock:
            self._manual_bulbs.update(saved)
            self._info_cache = list(self._manual_bulbs.values())
            reachable = False
            for ip in saved:
                bulb = self._get_or_create(ip)
                try:
                    await asyncio.wait_for(bulb.updateState(), timeout=STATE_TIMEOUT)
                    reachable = True
                except BULB_ERRORS as exc:
                    logger.info("Saved bulb %s did not respond: %s", ip, exc)
                    self._drop(ip)
            return reachable

    def _save_manual_bulbs(self) -> None:
        """Write the manual bulb list atomically."""
        BULB_FILE.parent.mkdir(parents=True, exist_ok=True)
        temp_file = BULB_FILE.with_suffix(".tmp")
        data = [info.model_dump() for info in self._manual_bulbs.values()]
        temp_file.write_text(json.dumps(data, indent=2) + "\n", encoding="utf-8")
        temp_file.replace(BULB_FILE)

    async def add_bulb_by_ip(self, ip: str) -> BulbInfo:
        """Add a bulb directly by IP, bypassing UDP broadcast discovery.

        Useful when broadcast discovery doesn't work on the host's network
        (common on macOS Wi-Fi, where broadcast replies get dropped even
        though direct unicast UDP to the bulb works fine) but the bulb's
        IP is already known.
        """
        async with self._lock:
            bulb = self._get_or_create(ip)
            name = ip
            mac = None
            try:
                await asyncio.wait_for(bulb.updateState(), timeout=STATE_TIMEOUT)
            except BULB_ERRORS as exc:
                self._drop(ip)
                raise BulbUnreachable(str(exc)) from exc

            try:
                bulb_type = await asyncio.wait_for(bulb.get_bulbtype(), timeout=STATE_TIMEOUT)
                if bulb_type is not None:
                    name = getattr(bulb_type, "name", None) or ip
            except Exception:
                pass
            try:
                mac = await asyncio.wait_for(bulb.getMac(), timeout=STATE_TIMEOUT)
            except Exception:
                mac = None

            info = BulbInfo(ip=ip, mac=mac, name=name)
            self._manual_bulbs[ip] = info
            self._info_cache = [b for b in self._info_cache if b.ip != ip] + [info]
            self._save_manual_bulbs()
            return info

    def _get_or_create(self, ip: str) -> wizlight:
        if ip not in self._bulbs_by_ip:
            self._bulbs_by_ip[ip] = wizlight(ip)
        return self._bulbs_by_ip[ip]

    def _drop(self, ip: str) -> None:
        """Evict a cached wizlight instance after a failed call.

        pywizlight opens one UDP socket per instance and never recreates it
        (_ensure_connection only builds a transport if one doesn't already
        exist). If that socket ever hits an OS-level error, every future send
        on it fails the same way forever — so we must throw the instance away
        and let the next call build a fresh one instead of getting stuck.
        """
        bulb = self._bulbs_by_ip.pop(ip, None)
        if bulb is not None and bulb.transport is not None:
            bulb.transport.close()

    async def get_state(self, ip: str) -> BulbState:
        bulb = self._get_or_create(ip)
        try:
            await asyncio.wait_for(bulb.updateState(), timeout=STATE_TIMEOUT)
        except BULB_ERRORS as exc:
            logger.info("Bulb %s unreachable: %s", ip, exc)
            self._drop(ip)
            return BulbState(
                ip=ip,
                on=False,
                brightness=0,
                mode="unknown",
                reachable=False,
                message="Bulb did not respond — check power and network.",
            )

        state_list = bulb.state
        state = state_list[0] if state_list else None
        if state is None:
            return BulbState(
                ip=ip,
                on=False,
                brightness=0,
                mode="unknown",
                reachable=False,
                message="No state returned by bulb.",
            )

        return self._normalize(ip, state)

    def _normalize(self, ip: str, state) -> BulbState:
        brightness = brightness_to_pct(state.get_brightness())
        # A zero-brightness bulb is treated as off in the UI even if its
        # protocol-level power flag remains on.
        on = bool(state.get_state()) and brightness > 0
        rgb = state.get_rgb()
        kelvin = state.get_colortemp()

        rgb_valid = rgb is not None and all(c is not None for c in rgb)

        scene_id_val = state.get_scene_id()
        scene_name = SCENES.get(scene_id_val) if scene_id_val is not None else None

        mode = "unknown"
        if scene_id_val is not None:
            mode = "scene"
        elif rgb_valid and any(c > 0 for c in rgb):
            mode = "color"
        elif kelvin:
            mode = "temp"
        elif on:
            mode = "temp"

        rssi = None
        try:
            rssi = state.pilotResult.get("rssi")
        except Exception:
            rssi = None

        speed = state.get_speed() if mode == "scene" else None

        return BulbState(
            ip=ip,
            on=on,
            brightness=brightness,
            mode=mode,
            # rgb/kelvin are reported whenever the bulb has them, regardless of
            # active mode — the frontend glow uses whichever is available to
            # render an accurate ambient color even for white-look scenes.
            rgb=tuple(int(c) for c in rgb) if rgb_valid else None,
            kelvin=kelvin,
            sceneId=scene_id_val,
            sceneName=scene_name,
            speed=speed,
            reachable=True,
            rssi=rssi,
        )

    async def set_power(self, ip: str, on: bool) -> None:
        bulb = self._get_or_create(ip)
        try:
            if on:
                await asyncio.wait_for(bulb.turn_on(), timeout=COMMAND_TIMEOUT)
            else:
                await asyncio.wait_for(bulb.turn_off(), timeout=COMMAND_TIMEOUT)
        except BULB_ERRORS as exc:
            self._drop(ip)
            raise BulbUnreachable(str(exc)) from exc

    async def set_brightness(self, ip: str, brightness_pct: int) -> None:
        bulb = self._get_or_create(ip)
        try:
            brightness = max(0, min(100, brightness_pct))
            pilot = PilotBuilder(brightness=brightness_to_255(brightness))
            if brightness == 0:
                # pywizlight clamps brightness to at least 1%; override that
                # clamp so the WiZ setPilot request carries dimming=0.
                pilot.pilot_params["dimming"] = 0
            await asyncio.wait_for(
                bulb.turn_on(pilot),
                timeout=COMMAND_TIMEOUT,
            )
        except BULB_ERRORS as exc:
            self._drop(ip)
            raise BulbUnreachable(str(exc)) from exc

    async def set_color(self, ip: str, r: int, g: int, b: int) -> None:
        bulb = self._get_or_create(ip)
        try:
            await asyncio.wait_for(
                bulb.turn_on(PilotBuilder(rgb=(r, g, b))),
                timeout=COMMAND_TIMEOUT,
            )
        except BULB_ERRORS as exc:
            self._drop(ip)
            raise BulbUnreachable(str(exc)) from exc

    async def set_temp(self, ip: str, kelvin: int) -> None:
        bulb = self._get_or_create(ip)
        try:
            await asyncio.wait_for(
                bulb.turn_on(PilotBuilder(colortemp=kelvin)),
                timeout=COMMAND_TIMEOUT,
            )
        except BULB_ERRORS as exc:
            self._drop(ip)
            raise BulbUnreachable(str(exc)) from exc

    async def set_scene(self, ip: str, scene_id: int, speed: Optional[int] = None) -> None:
        bulb = self._get_or_create(ip)
        builder_kwargs = {"scene": scene_id}
        if speed is not None and scene_id not in WHITE_SCENE_IDS:
            builder_kwargs["speed"] = speed
        try:
            await asyncio.wait_for(
                bulb.turn_on(PilotBuilder(**builder_kwargs)),
                timeout=COMMAND_TIMEOUT,
            )
        except BULB_ERRORS as exc:
            self._drop(ip)
            raise BulbUnreachable(str(exc)) from exc

    def list_scenes(self) -> list[SceneInfo]:
        return [
            SceneInfo(id=i, name=n, dynamic=i not in WHITE_SCENE_IDS)
            for i, n in sorted(SCENES.items())
            if i not in EXCLUDED_SCENE_IDS
        ]


class BulbUnreachable(Exception):
    pass


manager = WizManager()
