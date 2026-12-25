"""Rebuild the geographic and cultural layers of Gemora. Run from the project root.
Python 3.11+, pyyaml, shapely 2, pyshp. Pass the unmodified Natural Earth 50m land ZIP.
"""
from pathlib import Path
import json, math, sys, yaml, shutil, random
from shapely.geometry import shape, Polygon, Point
from shapely.ops import unary_union
import shapefile

out = Path("worldpacks/gemora")
out.mkdir(exist_ok=True)
base=Path("worldpacks/starter-mvp")
def write(file, data):
    (out/file).write_text(json.dumps(data,ensure_ascii=False,indent=2)+"\n",encoding="utf8")
def gloss(lines):
    return dict(x.split("|",1) for x in lines.strip().splitlines())
months=gloss("""
Viorel|Violet light returning through the broken sky on the first morning.
Kithra|Kin by choice. The month keeps the memory of the first shared hearths.
Serrin|Rows of notches on the cedar tablets used to count surviving households.
Neravel|The pale threads left on river stones when floodwater retreats.
Orith|The old word for a pack bell carried by a Mossback on a spring trail.
Caelune|A clear ring around the moon, a warning of strong tides.
Solenne|The single column of light that ended the war. The modern name entered the register after the victory.
Ildara|An ember carried from one recovering settlement to another.
Vaelith|The interlaced pattern of a shelter net, later adopted by the Violet Veil.
Marein|Salt left on an oar after crossing a drowned plain.
Halwen|A warm window marking an open refuge along a relay road.
Rhudra|Rust-red dust blown from exposed iron on the old plains.
Evendel|The last violet afterglow. Archive keepers seal the ledger at its passing.
""")
days=gloss("""
Auren|First watch. Open the shutters to read the dawn.
Silen|Listen for distant calls before sending your own.
Tavren|Mend the tool that kept your neighbour at work.
Pellin|Carry a share of the harvest to the common store.
Nareth|Read the water and light the channel beacons.
Eshar|Meet at the exchange and tell the news of the road.
Velin|Rest under the shelter net and remember the absent.
""")
world=yaml.safe_load((base/'world.yaml').read_text())
world.update(id="gemora-yar",name="Gemora · Years After Resonance",status="canon",default_seed=6557,
    description="Post-war settlements. Geographic reconstructions and connective histories are editorial additions.")
world['calendar']=dict(months_per_year=13,days_per_month=28,festival_days=0,leap_every_years=0,start_year=0,earth_epoch=6557,hours_per_day=26,
    month_names=list(months),day_names=list(days),season_by_month=['First watch']*3+['High light']*3+['Turning tide']*4+['Long dusk']*3)
world['tuning'].update(base_birth_rate_monthly=.0018,base_death_rate_monthly=.0014,migration_rate_monthly=.001,shock_daily_prob=.009,shock_cooldown_days=24)
shutil.copyfile(base/'lore_cycles.yaml',out/'lore_cycles.yaml')
goods=[g for g in json.loads((base/'commodities.json').read_text()) if g['id'] in ('grain','fish','timber','medicine','worldshard','rations','textiles')]
goods.append(dict(id='tidal_cell',name='Tidal Cell',category='energy',unit='cell',base_price_krm=26,perishability=.001,weight=1,demand_per_cap=.12))
write('commodities.json',goods)
factions=[]
for fid,name in [('central','Charter Settlements'),('tide','Tideway Compact'),('grove','Canopy Councils'),('relay','Long Relay'),('kiln','Kiln Assemblies')]:
    factions.append(dict(id=fid,name=name,reserve_assets_krm=850000,liquidity_krm=1000000,tax_rate=.11,interest_spread=.011,trade_tariff=.032,military_posture=.12,diplomacy_initial=[]))
world['currency'].update(initial_supply_krm=5000000,initial_reserve_krm=4250000,base_idr_per_krm=1200,floor_idr_per_krm=100)
write('factions.json',factions)
(out/'world.yaml').write_text(yaml.safe_dump(world,sort_keys=False,allow_unicode=True),encoding='utf8')
zones=[]
for zid,name,temp,amp,rain,phase,storm,desc in [
 ('pelagic','Pacific trade winds',26,1.7,.49,0,.08,'Open water stores summer heat. Seasonal currents carry plankton across the trench.'),
 ('polar','Southern ice cap',-29,-15,.08,0,.06,'A brief southern summer thaws the black rocks. Katabatic winds scour the ice shelf.'),
 ('rain','Equatorial rain',27,1.5,.72,0,.055,'Heavy rain feeds canopy rivers throughout the year.'),
 ('monsoon','Violet monsoon',28,2,.56,2,.066,'Onshore winds flood the lower terraces before the long dry crossing.'),
 ('north','Boreal shelf',1,19,.35,0,.046,'Thaw opens a short crossing between ice shelves.'),
 ('mild','Northern uplands',13,11,.47,0,.032,'A warm growing season separates two wind fronts.'),
 ('south','Southern oceanic',16,-8,.51,0,.06,'Storms run inland from the southern ocean during the northern summer.'),
 ('salt','Salt steppe',25,8,.14,0,.013,'Brine pans cool quickly after sunset.'),
 ('rift','Resonant highlands',9,7,.31,0,.039,'Shallow soils and crystalline dust interrupt the growing season.')]:
    curve=[math.cos(2*math.pi*(i-phase)/13) for i in range(13)]
    zones.append(dict(id=zid,name=name,description=desc,monthly_temp_c=[round(temp-amp*x,1) for x in curve],
      monthly_rainfall=[round(min(.95,rain*(1+(.65 if zid=='monsoon' else .23)*x)),3) for x in curve],
      drought_prob=.07 if zid=='salt' else .013,storm_prob=storm,surge_prob=.045 if zid=='rift' else .006,harvest_mod=.97 if zid in ('north','rift','salt') else 1.05,fuel_demand_mod=1.04 if zid=='north' else 1))
(out/'climate_zones.yaml').write_text(yaml.safe_dump(dict(zones=zones),sort_keys=False),encoding='utf8')
# id | name | degrees E,N | zone | biome | council | people | danger | origin | ecology & present condition
rows="""lira|Lirang Isle|114.835|-3.445|monsoon|Brackish mangrove|central|72300|1|Lirang is the ferrymen’s word for a ridge left above the tide.|Morneven Institute’s principal campus and headquarters stand above the salt line near Banjarbaru. Its seed vault and landing stairs are protected from the changing tide; mudskippers shelter below.
meratus|Meratus Steps|115.61|-2.4|rain|Cloud forest|grove|26300|2|The inland escarpment preserves its old name.|Hornbills carry resin fruit across the upper catchment. Stilt granaries feed the island ferries.
sambas|Glass Delta|109.35|1.25|rain|Peat swamp|tide|19200|3|Boat crews named the glittering silt at low water.|Peat roots trap shard dust. Pilots move the safe channel flags each flood.
iron|The Iron Citadel|104.32|30.65|mild|Terraced basin|central|42500|3|The frame of a fallen megastructure still supports the walls.|A fortified frontier region facing Forbidden Sector 7. Its walls and Spire of Echoes anchor the forward watch; roof gardens shelter mirrorwings above the foundries.
hollows|Verdant Hollows|100.4|19.55|monsoon|Fae forest|grove|33600|2|The old forest survived inside a fold of the leyline network.|Fae elders guide Mossback Drifters along shaded caravan trails. Surveyors stay at the forest edge.
kuro|Kuro Reach|139.0|36.8|mild|Cedar upland|relay|27800|2|Black cedar ridges mark the old island arc.|Windbreaks protect the eastern relays. Crane ponds return each thaw.
bayan|Bayan Mirror|107.8|49.1|rift|Alpine steppe|relay|17500|3|The frozen upland reflects the violet dawn twice.|Heliograph spires root on bare slopes. Herders move before the second reflection.
isle|Saltspire Haven|121.1|15.6|monsoon|Reef shelf|tide|21400|3|Pillars of salt mark the high tide of the fracture year.|Reef nurseries grow on submerged towers, clear of the Tideglass corridor.
kaia|Kaia Narrows|145|-6.15|rain|Montane forest|grove|24000|2|A pilot’s call for the gap between two cloud banks.|Fern groves catch fog. Traders carry medicines down to the coastal exchange.
opal|Opal Sound|138.7|-34.4|south|Inland sea coast|tide|32800|2|Opal colours shimmer in the flooded salt basin.|Seagrass beds feed shellfish farms. Tidal mills supply the southern crossings.
weft|Weft Cape|172.5|-43.2|south|Braided river|relay|12700|2|Glacial channels cross like threads on a loom.|River birds nest on gravel bars. The winter radio chain starts here.
lumen|Lumen Stair|78.6|23.0|monsoon|Teak plateau|central|47300|2|Lamps run up the terraces like a stairway.|Irrigation guilds breed salt-resistant rice and exchange seedlings with Lirang.
mara|Mara Sill|36.75|-1.3|rift|Rift savanna|grove|31300|3|The high sill divides two drowned valleys.|Grazers follow the high rim as warm springs release trace crystals.
south|Ember Cape|20.7|-33.5|south|Fire heath|kiln|24300|2|Coastal furnaces double as storm beacons.|Ash lilies flower after a burn. Kilns recycle metal lifted from the drowned railbeds.
dune|Dune Choir|-4.2|30.8|salt|Dune oasis|kiln|16800|3|Wind sings through the perforated levee stones.|Shade wells protect date palms. Watchers listen for fractures in the inland sea wall.
reed|Reed Meridian|32.7|19.0|salt|Floodplain|tide|31500|2|A line of reeds still follows the ancient river.|Marsh cats hunt among the cisterns. Lock keepers ration freshwater in the dry season.
briar|Briar Crown|12.6|47.5|mild|Mixed alpine forest|central|38400|2|The thorn hedge follows the crest of a drowned lowland.|Beekeepers pollinate cold orchards. Avalanche shutters guard the pass.
rime|Rime Relay|23.4|67.1|north|Lichen tundra|relay|10200|3|Hoarfrost seals the relay dishes each night.|Static-feeding fauna haunt derelict masts. Crews travel by sled in darkness.
volga|Volga Strand|50.5|54.5|mild|Inland marsh|tide|25700|2|The river name survived even as its banks became a gulf.|Reed beds filter brine. Barges follow old bridge piers through the fog.
sable|Sable Shelf|-128|54|north|Coastal taiga|relay|18300|2|The dark shelf lies under a permanent line of spruce.|Otter dens ring floating wharves. Winter crews carry the last relay west.
rose|Cinderose|-112.1|35.5|salt|Basalt desert|kiln|24600|3|A desert rose grows through the cinder vents.|Cold traps collect dew. Surveyors sample the western edge of the Scorched Wastes.
nine|Nine Locks|-76.7|43.7|mild|Freshwater shelf|central|42900|2|Nine salvaged gates control the inland passage.|Silver eels run between the locks. Grain lifts supply the northern coast.
quetzal|Quetzal Crown|-90.6|15.0|monsoon|Cloud forest|grove|20500|2|Green feathers mark the ridge road over the strait.|Canopy gardens keep seed lines apart from the coastal blight.
alto|Alto Verge|-74.0|-10.3|rain|Andean foothills|grove|30200|2|An old high road now ends at the edge of an inland bay.|Orchid collectors follow the retreating cloud line. Rafts take resin east.
pampa|Pampa Lantern|-61.5|-36.4|south|Wind grassland|kiln|29400|2|A chain of low lamps marks a path through tall grass.|Runners track burrowing grazers. Windmills charge the southern reserve.
aurora|Aurora Pier|-67.9|-54.4|south|Subpolar fjord|relay|9200|3|The southern lights gather over the old harbour.|Kelp anchors the storm nets. Crews relay ice reports to distant fleets."""


regions=[]
sites=[]
for i,line in enumerate(rows.splitlines()):
    rid,name,x,y,z,biome,f,pop,dl,root,desc=line.split('|')
    x,y,pop,dl=float(x),float(y),int(pop),int(dl)
    coastal=rid in 'lira sambas isle opal weft kuro south sable nine pampa aurora kaia'.split()
    deps=[]
    for j,g in enumerate(goods):
        cid=g['id']
        if cid=='rations': continue
        daily=pop/1000*(g['demand_per_cap']+{'grain':.15*.8,'fish':.15*.3}.get(cid,0))
        scale=1.24+((i*9+j*7)%11-5)*.024
        if cid=='grain': scale=1.68 if rid=='meratus' else .85 if rid=='lira' else scale
        if cid=='fish': scale=1.65 if coastal else 1.14
        renewable=True
        cap=round(daily*600,2)
        deps.append(dict(commodity_id=cid,capacity=cap,initial=round(cap*.9,2),renewable=renewable,
            regen_per_day=round(daily*9,3),extract_rate=round(daily*scale*(1.42 if cid=='worldshard' else 1.0),4)))
    tier={'rift':'Catalyst','rain':'Metamorphic','salt':'Crystalline'}.get(z,'Amorphous')
    regions.append(dict(id=rid,name=name,faction_id=f,climate_zone_id=z,biome=biome,coords=dict(x=x,y=y),
      elevation_m=39 if rid=='lira' else 20 if coastal else 860 if z=='rift' else 215,
      coastal=coastal,gec_tier=tier,danger_level=dl,comm_quality=.9 if f=='central' else .72,base_population=pop,
      initial_sentiment=76-dl*5,food_focus=1,industry_focus=1,resources=deps))
    sites.append(dict(id=rid,name=name,x=x,y=y,zone=z,biome=biome,root=root,desc=desc,danger=dl,
      goods=('Salt Fish · Tidal Cell' if coastal else 'Grain · Timber' if z in ['rain','monsoon','mild'] else 'Worldshard · Textiles'),
      council=next(a['name'] for a in factions if a['id']==f),offset=round(x*26/360)))
write('regions.json',regions)
pos={s['id']:(s['x'],s['y']) for s in sites}
routes=[]
for mode,edges in [('river','lira-meratus lira-sambas reed-mara volga-briar'),
    ('sea','lira-isle lira-opal lira-kaia sambas-lumen isle-kuro isle-kaia kaia-opal opal-weft south-opal south-aurora south-pampa nine-briar dune-quetzal sable-kuro weft-aurora'),
    ('land','iron-hollows hollows-lumen iron-bayan lumen-reed bayan-volga rime-volga briar-rime reed-dune mara-south sable-rose rose-nine rose-quetzal quetzal-alto alto-pampa pampa-aurora'),
    ('relay','lira-iron hollows-meratus lira-kuro lira-lumen iron-briar sable-nine dune-briar lira-hollows')]:
    for pair in edges.split():
        a,b=pair.split('-')
        x,y=pos[a]; u,v=pos[b]
        distance=math.hypot(min(abs(x-u),360-abs(x-u))*math.cos(math.radians((y+v)/2)),y-v)
        routes.append(dict(id=pair,from_region=a,to_region=b,mode=mode,distance_days=round(max(.5,distance/(24 if mode=='relay' else 6)),1),
            capacity=120,base_cost_krm=.4,base_risk=.01,weather_sensitivity=1.14 if mode in ['sea','river'] else .46,tidal_sensitive=mode in ['river','sea'],bidirectional=True))
write('routes.json',routes)
# Uninhabited places never participate in demography or commodity consumption.
for line in """wastes|The Scorched Wastes|-100|39|salt|Crystal barrens|4|Named by caravans for glassy fields left after the Resonance.|No permanent settlement. Extraction teams work short shifts above the fractured plain.
sector|Forbidden Sector 7|92|43|rift|Ruined sanctuary|5|A survey designation retained after the cathedral collapsed.|Exclusion perimeter. Access to the inner ring is closed.
tideglass|Tideglass Passage|-155|14|pelagic|Pelagic trench|5|Named for the translucent Leviathans of the former Pacific.|Shipping lanes divert around the deep migration corridor.
nacre|Nacre Sea|136|-27|salt|Saline shallows|3|Pearlescent shells ring the drowned interior of Australia.|A fractured southern sill admitted seawater. The flats become a seasonal nursery.
serein|Serein Gulf|-61|-3|rain|Flooded rainforest|3|Water hangs like a veil above the former floodplain.|A sinking basin let the ocean follow the old river. Rafts thread the surviving canopy.
hush|Hush Basin|14|25|salt|Salt lagoon|3|The dunes absorb all sound from the water.|Collapsed aquifers joined a chain of brine pans. White microbial mats line the eastern rim.
lantern|Lantern Sea|114.46|-3.57|monsoon|Tidal nursery|2|Ferry lights mark the drowned branches of the old delta.|A subsided river mouth flooded the plain around Lirang. Two channels now reach the southern ocean.
rift|Fallow Rift|33|0|rift|Geothermal lakes|4|Farmers left the warm shore uncultivated after the ground split.|A chain of freshwater basins became a single trough. Hot vents feed a copper-coloured bloom.
ice|The Silent Rim|35|-77|polar|Polar ice|4|Surviving polar stations fell silent at the First Dawn.|Dry ice valleys shelter slow growing violet lichen. Seasonal crews return by ship.""".splitlines():
    rid,name,x,y,z,biome,dl,root,desc=line.split('|')
    sites.append(dict(id=rid,name=name,x=float(x),y=float(y),zone=z,biome=biome,danger=int(dl),root=root,desc=desc,
        wild=True,offset=round(float(x)*26/360)))
# A fictional reconstruction, not a uniform elevation flood. Each polygon represents a distinct subsidence.
floods=[
 [(113,-5),(113.9,-3),(114.1,-2.8),(114.55,-1.86),(114.85,-2.32),(114.63,-2.76),(115.13,-2.96),(115.31,-3.3),(115.1,-3.63),(115.51,-4.21),(115,-5)],
 [(135,-36),(135.65,-32),(134,-30),(132,-29),(132.8,-26),(135,-25),(136,-23),(139,-25),(140,-28),(138,-30),(137,-33),(137,-36)],
 [(-48,2),(-54,1),(-58,-1),(-62,-.5),(-64,-2),(-68,-3.1),(-65,-4),(-59,-4.2),(-55,-2.8),(-51,-2),(-48,-1)],
 [(9,27),(13,29),(16,27),(20,26),(18,22),(13,21),(11,24)],
 [(34,6),(35,3),(34,0),(35,-5),(33,-10),(32.5,-6),(30,-3),(32,1)],
 [(-92,27),(-94,31),(-92,35),(-91,39),(-89,36),(-90,32),(-88,30),(-88,27)],
 [(1,54),(6,51),(10,52),(13,54),(8,57)],
 [(47,46),(47,51),(48,54),(50,53),(49,49),(51,47),(52,45)],
 [(119,38),(117,37),(115,34),(117,32),(119,31),(123,30),(124,38)]]
islands=[[(114.698,-3.43),(114.745,-3.37),(114.813,-3.34),(114.858,-3.398),(114.932,-3.424),(114.964,-3.5),(114.916,-3.537),(114.876,-3.601),(114.815,-3.523),(114.769,-3.525)],
 [(114.36,-3.29),(114.5,-3.21),(114.55,-3.28),(114.42,-3.41)],
 [(114.65,-3.77),(114.72,-3.7),(114.77,-3.78),(114.72,-3.8)],
 [(136,-27.4),(137,-27.9),(137,-28.2),(136.4,-28.1)],
 [(-60,-1.4),(-59,-1.3),(-57,-2.1),(-59,-2.2)]]
# Break long edges into coves, with a repeatable survey outline at every scale.
rng=random.Random(6557)
def shoreline(poly,depth):
    def split(a,b,n):
        if not n: return [a]
        x,y=a; u,v=b
        q=rng.uniform(-.19,.19)
        m=((x+u)/2+(v-y)*q,(y+v)/2-(u-x)*q)
        return split(a,m,n-1)+split(m,b,n-1)
    return [p for a,b in zip(poly,poly[1:]+poly[:1]) for p in split(a,b,depth)]
floods=[shoreline(f,5) for f in floods]
islands=[shoreline(f,4) for f in islands]
water=unary_union([Polygon(f).buffer(0) for f in floods])
land=[]
with shapefile.Reader(sys.argv[1]) as reader:
    for s in reader.iterShapes():
        p=shape(s.__geo_interface__).buffer(0)
        if p.area<.075: continue
        p=p.simplify(.075)
        if not p.is_empty: land.append(p)
old=unary_union(land)
solid=unary_union([old.difference(water)]+[Polygon(f).buffer(0) for f in islands])
lost=old.difference(solid)
for rid,xy in pos.items():
    assert solid.covers(Point(*xy)),rid
assert Polygon(islands[0]).contains(Point(*pos['lira']))
assert water.contains(Polygon(islands[0]))
def path(ring):
    return 'M'+' '.join(f'{round((x+180)*1000)},{round((90-y)*1000)}' for x,y in list(ring.coords)[:-1])+'Z'
paths=[path(p.exterior)+''.join(path(r) for r in p.interiors) for p in solid.geoms if p.area>.0001]
web=Path('../morneven-website/public/gemora')
web.mkdir(parents=True,exist_ok=True)
def publish(file,obj):
    (web/file).write_text(json.dumps(obj,separators=(',',':'),ensure_ascii=False),encoding='utf8')
publish('land.json',paths)
# Small polygons are survey interpretations. The sea is already in place at year 0.
# The delta evolves after 14 YAR, independently of the global coastline.
changes=[]
for year,title,description,rings in [
 (14,'The broken bank','A storm tide during the last campaign stripped the lower bank. The exposed ridge became a landing for survivors.',
  [[(114.717,-3.437),(114.693,-3.457),(114.744,-3.477),(114.76,-3.457)]]),
 (24,'Lantern flats','The ferry crews marked a silt bar west of the landing. Reeds sheltered the first mudskipper pools.',
  [[(114.654,-3.452),(114.667,-3.471),(114.695,-3.47),(114.683,-3.45)]]),
 (49,'The living weir','With less silt arriving from Meratus, mangrove roots held the western bar in place. Nets moved into the sheltered channel.',
  [[(114.642,-3.441),(114.652,-3.465),(114.681,-3.482),(114.714,-3.472),(114.702,-3.448),(114.666,-3.448)]]),
 (62,'Two ways home','A storm cut through the middle of the bar. Ferries can now leave by either channel. Both close during a storm warning.',
  [[(114.642,-3.441),(114.652,-3.465),(114.668,-3.475),(114.679,-3.45)],
   [(114.683,-3.473),(114.699,-3.481),(114.714,-3.469),(114.702,-3.448),(114.692,-3.447)]])]:
    shapes=[Polygon(shoreline(r,3)).buffer(0) for r in rings]
    assert all(water.contains(p) and not p.covers(Point(*pos['lira'])) for p in shapes)
    changes.append(dict(year=year,title=title,description=description,shape=''.join(path(p.exterior) for p in shapes)))
publish('atlas.json',dict(changes=changes,lost=[path(p.exterior)+''.join(path(r) for r in p.interiors) for p in lost.geoms if p.area>.0001],sites=sites,zones=zones,months=months,days=days,routes=[dict(id=r['id'],a=r['from_region'],b=r['to_region'],mode=r['mode']) for r in routes]))

