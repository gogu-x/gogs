import { useEffect, useState } from 'react'
import { observer } from 'mobx-react-lite'
import { Alert, Button, Card, Drawer, Empty, Form, Input, InputNumber, Select, Space, Switch, Table, Tag } from 'antd'
import { PlusOutlined, SearchOutlined } from '@ant-design/icons'
import { gmtApi } from '../api/client'
import type { ConsoleModel } from '../store/model'
import type { Server } from '../store/data'

const policies = ['开放登录','仅白名单','暂停登录']
export const Zones=observer(function Zones({c}:{c:ConsoleModel}) {
  const [current,setCurrent]=useState<Server|null>()
  const [query,setQuery]=useState('')
  const [error,setError]=useState('')
  const [saving,setSaving]=useState(false)
  const [form]=Form.useForm()
  const zones=c.p.servers
  const pending=zones.some(z=>z.pending)
  useEffect(()=>{
    if(!pending) return
    const timer=window.setTimeout(()=>void c.syncFromServer(),3000)
    return ()=>window.clearTimeout(timer)
  },[c,zones,pending])
  const edit=(z:Server|null, toggle=false)=>{
    setCurrent(z)
    setError('')
    form.setFieldsValue(z ? {...z,open:toggle?!z.open:z.open,rule:z.rule??-1,reason:''} : {
      id:Math.max(0,...zones.map(v=>v.id))+1,name:'',endpoint:'',open:false,test:false,rule:-1,reason:'',
    })
  }
  const save=async()=>{
    const values=await form.validateFields()
    setSaving(true)
    try {
      await gmtApi.saveZone({...current,...values,rule:values.rule===-1?null:values.rule},values.reason.trim(),!current)
      setCurrent(undefined)
      c.flash('区服配置已保存')
      await c.syncFromServer()
    } catch(e){setError((e as Error).message)} finally {setSaving(false)}
  }
  return <Card title={<Space>全部区服 <Tag>{zones.length}</Tag></Space>} extra={<Space wrap>
    <Input prefix={<SearchOutlined/>} allowClear placeholder="区服名称或编号" value={query} onChange={e=>setQuery(e.target.value)}/>
    {!c.p.approver&&<Button type="primary" icon={<PlusOutlined/>} onClick={()=>edit(null)}>新增区服</Button>}
  </Space>}>
    {pending && <Alert type="warning" showIcon title="部分区服的准入规则尚未同步，账号平台暂时沿用上次确认的规则。"/>}
    <Table<Server> rowKey="id" scroll={{x:900}} dataSource={zones.filter(z=>c.serverName(z.id).toLowerCase().includes(query.trim().toLowerCase()))}
      locale={{emptyText:<Empty description="暂无匹配的区服"/>}} columns={[
        {title:'区服',render:(_,z)=><><b>{c.serverName(z.id)}</b><div style={{color:'#65768b'}}>{z.endpoint}</div></>},
        {title:'环境',render:(_,z)=>z.test?'测试服':'正式服'},
        {title:'准入状态',render:(_,z)=>z.pending?<Tag color="gold">待同步</Tag>:<Tag color={z.open?'green':'orange'}>{z.open?'开放':'维护'}</Tag>},
        {title:'登录规则',render:(_,z)=>z.rule===null?'继承项目':policies[z.rule]},
        {title:'运行节点',render:(_,z)=>z.nodes||<Tag>未连接</Tag>},
        {title:'在线人数',dataIndex:'online'},
        {title:'操作',render:(_,z)=><Space>
          <Button type="link" onClick={()=>{c.go('players');c.zone=z.id}}>角色</Button>
          {!c.p.approver&&<><Button onClick={()=>edit(z)}>编辑</Button>
          <Button danger={z.open} onClick={()=>edit(z,true)}>{z.open?'维护':'开服'}</Button></>}
        </Space>},
      ]}/>
    <Drawer open={current!==undefined} title={current?'编辑区服 · '+c.serverName(current.id):'新增区服'} forceRender
      onClose={()=>setCurrent(undefined)} extra={<Button type="primary" loading={saving} onClick={save}>确认保存</Button>}>
      <Form form={form} layout="vertical">
        <Form.Item label="区服编号" name="id" rules={[{required:true}]}><InputNumber disabled={!!current} min={1} max={999999} precision={0}/></Form.Item>
        <Form.Item label="区服名称" name="name" rules={[{required:true,whitespace:true}]}><Input maxLength={48}/></Form.Item>
        <Form.Item label="连接地址" name="endpoint" rules={[{required:true,whitespace:true}]}><Input maxLength={256}/></Form.Item>
        <Form.Item name="test" label="测试服" valuePropName="checked"><Switch/></Form.Item>
        <Form.Item name="open" label="开放状态" valuePropName="checked"><Switch checkedChildren="开放" unCheckedChildren="维护"/></Form.Item>
        <Form.Item name="rule" label="登录规则"><Select options={[{value:-1,label:'继承项目'},...policies.map((label,value)=>({label,value}))]}/></Form.Item>
        <Form.Item noStyle shouldUpdate>{()=> <Alert showIcon type="warning" title={form.getFieldValue('open')?'开放登录需要游戏节点已启动。':'维护将阻止注册和登录，已接入 GMT 的节点会断开在线玩家。'}/>}</Form.Item>
        <Form.Item name="reason" label="操作原因" rules={[{required:true,whitespace:true}]}><Input.TextArea maxLength={160}/></Form.Item>
        {error&&<Alert type="error" title={error}/>}
      </Form>
    </Drawer>
  </Card>
})
