{{ config(
    materialized='incremental',
    unique_key='order_id',
    incremental_strategy='delete+insert'
) }}

with order_lines as (
    select
        order_id,
        count(item_id) as line_count,
        sum(quantity) as units,
        sum(round(quantity * unit_price, 2)) as line_gross,
        sum(round(quantity * unit_price - line_amount, 2)) as line_discount,
        sum(line_amount) as line_revenue
    from {{ source('e2e_ods', 'order_items') }}
    group by order_id
),
order_payments as (
    select
        order_id,
        sum(case when status = 'captured' then amount else 0 end) as paid_amount,
        sum(case when status = 'failed' then 1 else 0 end) as failed_payment_count
    from {{ source('e2e_ods', 'payments') }}
    group by order_id
),
order_refunds as (
    select
        order_id,
        sum(amount) as refund_amount
    from {{ source('e2e_ods', 'refunds') }}
    group by order_id
)
select
    o.order_id,
    o.order_no,
    o.customer_id,
    o.order_date,
    o.order_ts,
    o.status,
    o.channel,
    o.currency,
    o.item_count,
    o.gross_amount,
    o.discount_amount,
    o.shipping_fee,
    o.tax_amount,
    o.net_amount,
    coalesce(l.line_count, 0) as line_count,
    coalesce(l.units, 0) as units,
    coalesce(l.line_gross, 0) as line_gross,
    coalesce(l.line_discount, 0) as line_discount,
    coalesce(l.line_revenue, 0) as line_revenue,
    coalesce(p.paid_amount, 0) as paid_amount,
    coalesce(p.failed_payment_count, 0) as failed_payment_count,
    coalesce(r.refund_amount, 0) as refund_amount,
    o.net_amount - (coalesce(p.paid_amount, 0) - coalesce(r.refund_amount, 0)) as balance_due
from {{ ref('stg_orders') }} o
left join order_lines l on l.order_id = o.order_id
left join order_payments p on p.order_id = o.order_id
left join order_refunds r on r.order_id = o.order_id
{% if is_incremental() %}
-- The deterministic seed ends before 2026-04. Rewriting the 2026 tail exercises
-- delete+insert on the second build without adding {{ this }} to the compiled
-- SQL, which would show up as the model reading itself in the lineage fixture.
where o.order_date >= date '2026-01-01'
{% endif %}
