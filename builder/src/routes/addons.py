"""Settings -> Add-ons (addons.py): apps that go along with Argos, as sidebar links with a health dot."""
from __future__ import annotations

from flask import Blueprint, current_app, request

from .. import addons
from ..web import body, err, ok
from .security import _may_change

bp = Blueprint("addons", __name__)


def _store():
    return current_app.extensions["pb"].store


def _listing(fresh: bool = False):
    adds = addons.listed(_store())
    hp = addons.health(adds, fresh=fresh)
    return ok(addons=[{**a, "open": a["link"] or a["url"], "health_state": hp.get(a["name"], {})} for a in adds],
              suggested=[s for s in addons.SUGGESTED if s["name"] not in {a["name"] for a in adds}])


@bp.get("/api/addons")
def addons_list():
    if not _may_change():
        return err("log in to see this", 401)
    return _listing(fresh=bool(request.args.get("fresh")))


@bp.post("/api/addons")
def addons_save():
    """Add or change (``replace``: its old name) an add-on."""
    if not _may_change():
        return err("log in to change this", 401)
    d = body()
    try:
        addons.save(_store(), d, replace=str(d.get("replace") or ""))
    except ValueError as exc:
        return err(str(exc))
    current_app.extensions["pb"].event("settings", f"add-on {str(d.get('name') or '').strip()} saved")
    return _listing(fresh=True)


@bp.delete("/api/addons/<name>")
def addons_delete(name):
    if not _may_change():
        return err("log in to change this", 401)
    addons.remove(_store(), name)
    return _listing()
