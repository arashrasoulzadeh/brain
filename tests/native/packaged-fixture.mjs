// Test-only fixture for an already running, disposable packaged backend.
// Never run against production: loopback origin and an explicit test project.
import assert from "node:assert/strict";

const base = process.env.BRAIN_NATIVE_TEST_ORIGIN;
const [project, phase, ...args] = process.argv.slice(2);
assert.ok(base && /^http:\/\/127\.0\.0\.1:[0-9]+$/.test(base));
assert.ok(["native-kotlin-ci","native-flutter-ci"].includes(project));
const prefix = base + "/" + project;
const login = await fetch(base + "/_system/admin/session", {
  method:"POST", headers:{"content-type":"application/json"},
  body:JSON.stringify({username:"ci-operator",secret:"ci-fixture-only"}),
  signal:AbortSignal.timeout(20000),redirect:"error",
});
assert.ok(login.ok,"fixture login denied");
const {session} = await login.json();
const headers = {authorization:"Bearer "+session,"content-type":"application/json"};
async function action(operation, extra={}) {
  const namespace = ["project.create","plugin.readiness"].includes(operation) ? "_system" : project;
  const response = await fetch(base+"/"+namespace+"/admin/actions",{
    method:"POST",headers,redirect:"error",signal:AbortSignal.timeout(20000),
    body:JSON.stringify({operation,project_id:project,plugin_id:"access-management",version:"0.1.0",...extra}),
  });
  assert.ok(response.ok,operation+" HTTP "+response.status);
  return response.json();
}
async function model(operation,payload) {
  const result = await action("plugin.invoke",{target_operation:operation,payload});
  assert.equal(result.Success,true,operation);
  return JSON.parse(Buffer.from(result.Payload,"base64").toString("utf8"));
}
async function grant(id,principal,plugin,operation,capability,resource) {
  return model("access.rules.create",{id,fields:{
    principal,plugin,version:"0.1.0",operation,capability,resource,allowed:true,
  }});
}
const users = args.slice(0,2);
function validateUsers() {
  assert.equal(users.length,2);
  assert.notEqual(users[0],users[1]);
  for (const user of users) {
    assert.ok(user.startsWith(project+":"));
    assert.match(user.slice(project.length+1),/^guest-[a-f0-9]{16}$/);
  }
}
switch (phase) {
  case "setup": {
    assert.equal(args.length,0);
    await action("project.create");
    const catalog = await fetch(prefix+"/admin/plugins",{headers,redirect:"error",signal:AbortSignal.timeout(20000)});
    assert.ok(catalog.ok);
    const {manifests} = await catalog.json();
    for (const id of ["auth","matchmaking","rooms","arena","games","access-management"]) {
      const manifest = manifests.find(m=>m.ID===id);
      assert.equal(manifest?.Version,"0.1.0");
      const identity = {plugin_id:id,version:manifest.Version};
      await action("plugin.install",identity);
      await action("plugin.readiness",{...identity,ready:true});
      for (const capability of manifest.Capabilities ?? []) await action("plugin.grant",{...identity,capability});
      await action("plugin.enable",identity);
      if (id==="matchmaking") await action("plugin.configure",{...identity,values:{matchSize:2,ticketTtlSeconds:3600}});
    }
    for (const op of ["auth.guest","auth.resume","auth.refresh"]) await grant(op.replaceAll(".","-"),"public","auth",op,op,"");
    await grant("auth-identity","host","auth","auth.identity","auth.session","");
    break;
  }
  case "tickets": {
    assert.equal(args.length,2);
    validateUsers();
    for (let i=0;i<2;i++) {
      for (const op of ["queue","status","match","cancel"]) {
        const operation="matchmaking.player."+op;
        await grant("p"+i+"-"+op,"user:"+users[i],"matchmaking",operation,operation,"ticket-"+i);
        await grant("p"+i+"-cancelled-"+op,"user:"+users[i],"matchmaking",operation,operation,"cancelled-"+i);
      }
    }
    break;
  }
  case "room": {
    assert.equal(args.length,3);
    validateUsers();
    const room=args[2];
    assert.match(room,/^match-[a-zA-Z0-9_-]+$/);
    for (let i=0;i<2;i++) {
      const principal="user:"+users[i];
      await grant("p"+i+"-room",principal,"rooms","rooms.player.provision","rooms.player.provision",room);
      await grant("p"+i+"-arena",principal,"arena","arena.player.start","arena.player.start",room);
      await grant("p"+i+"-snapshot",principal,"arena","arena.player.snapshot","arena.snapshot",room);
      for (const op of ["start","move","snapshot","connect","watch"]) {
        await grant("p"+i+"-game-"+op,principal,"games","games.player."+op,"games.play",room);
      }
    }
    break;
  }
  case "worker-stop":
  case "worker-recover": {
    assert.equal(args.length,1);
    const plugin_id=args[0];
    assert.ok(["auth","matchmaking","games"].includes(plugin_id));
    if (phase==="worker-stop") {
      await action("plugin.stop",{plugin_id,confirmed:true});
    } else {
      await action("plugin.recover",{plugin_id});
      await action("plugin.worker.start",{plugin_id});
    }
    break;
  }
  case "revoke-watch": {
    assert.equal(args.length,0);
    const id="p1-game-watch";
    const record=await model("access.rules.read",{id});
    assert.ok(record.revision);
    await model("access.rules.revoke",{id,revision:record.revision});
    break;
  }
  default: throw new Error("unknown fixture phase");
}
